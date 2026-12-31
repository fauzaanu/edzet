import { contextBridge, ipcRenderer } from 'electron';

export const EXTENSION_API_IPC_CHANNEL = 'edzet:ext-api';
export const EXTENSION_EVENT_IPC_CHANNEL = 'edzet:ext-event';

export interface ExtensionApiTransport {
  invoke: (method: string, params?: unknown) => Promise<unknown>;
  onEvent: (listener: (eventName: string, args: unknown[]) => void) => void;
}

/**
 * Self-contained main-world installer executed via
 * `contextBridge.executeInMainWorld({ func, args: [transport] })` in both
 * MV3 extension service workers and extension HTML frames (`chrome-extension://*`).
 *
 * IMPORTANT: Because Electron serializes `func.toString()` into the target world,
 * this function MUST NOT reference any outer module-scope variables or imports.
 */
export function installChromeExtensionApiBridgeInMainWorld(
  transport: ExtensionApiTransport,
): boolean {
  const g = globalThis as unknown as {
    chrome?: Record<string, unknown>;
    window?: unknown;
  };
  const chromeObj = typeof g.chrome === 'object' && g.chrome ? g.chrome : null;
  if (!chromeObj) {
    return false;
  }
  if (chromeObj.__edzetApiBridgeInstalled) {
    return true;
  }
  Object.defineProperty(chromeObj, '__edzetApiBridgeInstalled', {
    value: true,
    enumerable: false,
    configurable: false,
  });

  const eventRegistry = new Map<string, Set<(...args: unknown[]) => void>>();

  function createChromeEvent(eventName: string) {
    let listeners = eventRegistry.get(eventName);
    if (!listeners) {
      listeners = new Set();
      eventRegistry.set(eventName, listeners);
    }
    const listenerSet = listeners;
    return {
      addListener(fn: (...args: unknown[]) => void) {
        if (typeof fn === 'function') {
          listenerSet.add(fn);
        }
      },
      removeListener(fn: (...args: unknown[]) => void) {
        listenerSet.delete(fn);
      },
      hasListener(fn: (...args: unknown[]) => void) {
        return listenerSet.has(fn);
      },
      hasListeners() {
        return listenerSet.size > 0;
      },
      addRules(_rules: unknown, cb?: (rules: unknown[]) => void) {
        if (typeof cb === 'function') {
          queueMicrotask(() => cb([]));
          return undefined;
        }
        return Promise.resolve([]);
      },
      getRules(_ids?: unknown, cb?: (rules: unknown[]) => void) {
        const fn = typeof _ids === 'function' ? (_ids as (rules: unknown[]) => void) : cb;
        if (typeof fn === 'function') {
          queueMicrotask(() => fn([]));
          return undefined;
        }
        return Promise.resolve([]);
      },
      removeRules(_ids?: unknown, cb?: () => void) {
        const fn = typeof _ids === 'function' ? (_ids as () => void) : cb;
        if (typeof fn === 'function') {
          queueMicrotask(() => fn());
          return undefined;
        }
        return Promise.resolve();
      },
    };
  }

  function bridgeChromeEvent(
    container: Record<string, unknown>,
    propName: string,
    eventName: string,
    options?: { forwardToNative?: boolean },
  ) {
    const bridged = createChromeEvent(eventName);
    const existing = container[propName] as
      | {
          addListener?: (fn: (...args: unknown[]) => void) => void;
          removeListener?: (fn: (...args: unknown[]) => void) => void;
          hasListener?: (fn: (...args: unknown[]) => void) => boolean;
          hasListeners?: () => boolean;
        }
      | undefined;

    if (!existing || typeof existing !== 'object') {
      try {
        Object.defineProperty(container, propName, {
          value: bridged,
          writable: true,
          configurable: true,
          enumerable: true,
        });
      } catch {
        container[propName] = bridged;
      }
      return bridged;
    }

    const forwardNative = Boolean(options?.forwardToNative);
    const nativeAdd =
      forwardNative && typeof existing.addListener === 'function'
        ? existing.addListener.bind(existing)
        : null;
    const nativeRemove =
      forwardNative && typeof existing.removeListener === 'function'
        ? existing.removeListener.bind(existing)
        : null;
    const nativeHas =
      forwardNative && typeof existing.hasListener === 'function'
        ? existing.hasListener.bind(existing)
        : null;
    const nativeHasAny =
      forwardNative && typeof existing.hasListeners === 'function'
        ? existing.hasListeners.bind(existing)
        : null;

    const combined = {
      addListener(fn: (...args: unknown[]) => void) {
        bridged.addListener(fn);
        if (nativeAdd) {
          try {
            nativeAdd(fn);
          } catch {
            // ignore native registration failure
          }
        }
      },
      removeListener(fn: (...args: unknown[]) => void) {
        bridged.removeListener(fn);
        if (nativeRemove) {
          try {
            nativeRemove(fn);
          } catch {
            // ignore
          }
        }
      },
      hasListener(fn: (...args: unknown[]) => void) {
        return bridged.hasListener(fn) || (nativeHas ? Boolean(nativeHas(fn)) : false);
      },
      hasListeners() {
        return bridged.hasListeners() || (nativeHasAny ? Boolean(nativeHasAny()) : false);
      },
      addRules: bridged.addRules,
      getRules: bridged.getRules,
      removeRules: bridged.removeRules,
    };

    try {
      Object.defineProperty(container, propName, {
        value: combined,
        writable: true,
        configurable: true,
        enumerable: true,
      });
      if (container[propName] === combined) {
        return combined;
      }
    } catch {
      // Fallback: patch event methods directly on the existing object.
    }

    try {
      existing.addListener = combined.addListener;
      existing.removeListener = combined.removeListener;
      existing.hasListener = combined.hasListener;
      existing.hasListeners = combined.hasListeners;
    } catch {
      // ignore read-only native event object
    }
    return existing;
  }

  function dispatchEvent(eventName: string, args: unknown[]) {
    const listeners = eventRegistry.get(eventName);
    if (!listeners || listeners.size === 0) return;
    const safeArgs = Array.isArray(args) ? args : [];
    for (const fn of Array.from(listeners)) {
      try {
        fn(...safeArgs);
      } catch {
        // Isolate extension listener exceptions so other listeners still run.
      }
    }
  }

  if (transport && typeof transport.onEvent === 'function') {
    transport.onEvent((eventName: string, args: unknown[]) => {
      dispatchEvent(eventName, args);
    });
  }

  function callApi<T>(
    method: string,
    params: unknown,
    callback?: ((result: T) => void) | undefined,
  ): Promise<T> | undefined {
    const promise = Promise.resolve(transport.invoke(method, params)) as Promise<T>;
    if (typeof callback === 'function') {
      promise.then(
        (res) => {
          try {
            callback(res);
          } catch {
            // ignore extension callback errors
          }
        },
        () => {
          try {
            callback(undefined as unknown as T);
          } catch {
            // ignore
          }
        },
      );
      return undefined;
    }
    return promise;
  }

  function resolveValue<T>(
    value: T,
    callback?: ((result: T) => void) | undefined,
  ): Promise<T> | undefined {
    if (typeof callback === 'function') {
      queueMicrotask(() => {
        try {
          callback(value);
        } catch {
          // ignore
        }
      });
      return undefined;
    }
    return Promise.resolve(value);
  }

  // -------------------------------------------------------------------------
  // chrome.webNavigation (missing in Electron 45 — crashes Bitwarden SW!)
  // -------------------------------------------------------------------------
  if (!chromeObj.webNavigation) {
    chromeObj.webNavigation = {
      onBeforeNavigate: createChromeEvent('webNavigation.onBeforeNavigate'),
      onCommitted: createChromeEvent('webNavigation.onCommitted'),
      onDOMContentLoaded: createChromeEvent('webNavigation.onDOMContentLoaded'),
      onCompleted: createChromeEvent('webNavigation.onCompleted'),
      onErrorOccurred: createChromeEvent('webNavigation.onErrorOccurred'),
      onCreatedNavigationTarget: createChromeEvent('webNavigation.onCreatedNavigationTarget'),
      onReferenceFragmentUpdated: createChromeEvent('webNavigation.onReferenceFragmentUpdated'),
      onTabReplaced: createChromeEvent('webNavigation.onTabReplaced'),
      onHistoryStateUpdated: createChromeEvent('webNavigation.onHistoryStateUpdated'),
      getFrame(details: unknown, cb?: (frame: unknown) => void) {
        return callApi('webNavigation.getFrame', details, cb);
      },
      getAllFrames(details: unknown, cb?: (frames: unknown) => void) {
        return callApi('webNavigation.getAllFrames', details, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.windows (missing in Electron 45)
  // -------------------------------------------------------------------------
  if (!chromeObj.windows) {
    chromeObj.windows = {
      WINDOW_ID_NONE: -1,
      WINDOW_ID_CURRENT: -2,
      onCreated: createChromeEvent('windows.onCreated'),
      onRemoved: createChromeEvent('windows.onRemoved'),
      onFocusChanged: createChromeEvent('windows.onFocusChanged'),
      onBoundsChanged: createChromeEvent('windows.onBoundsChanged'),
      get(windowId: number, queryOptions?: unknown, cb?: (win: unknown) => void) {
        const callback = typeof queryOptions === 'function' ? (queryOptions as (w: unknown) => void) : cb;
        const opts = typeof queryOptions === 'object' && queryOptions ? queryOptions : {};
        return callApi('windows.get', { windowId, queryOptions: opts }, callback);
      },
      getCurrent(queryOptions?: unknown, cb?: (win: unknown) => void) {
        const callback = typeof queryOptions === 'function' ? (queryOptions as (w: unknown) => void) : cb;
        const opts = typeof queryOptions === 'object' && queryOptions ? queryOptions : {};
        return callApi('windows.getCurrent', { queryOptions: opts }, callback);
      },
      getLastFocused(queryOptions?: unknown, cb?: (win: unknown) => void) {
        const callback = typeof queryOptions === 'function' ? (queryOptions as (w: unknown) => void) : cb;
        const opts = typeof queryOptions === 'object' && queryOptions ? queryOptions : {};
        return callApi('windows.getLastFocused', { queryOptions: opts }, callback);
      },
      getAll(queryOptions?: unknown, cb?: (wins: unknown) => void) {
        const callback = typeof queryOptions === 'function' ? (queryOptions as (w: unknown) => void) : cb;
        const opts = typeof queryOptions === 'object' && queryOptions ? queryOptions : {};
        return callApi('windows.getAll', { queryOptions: opts }, callback);
      },
      create(createData?: unknown, cb?: (win: unknown) => void) {
        const callback = typeof createData === 'function' ? (createData as (w: unknown) => void) : cb;
        const data = typeof createData === 'object' && createData ? createData : {};
        return callApi('windows.create', data, callback);
      },
      update(windowId: number, updateInfo?: unknown, cb?: (win: unknown) => void) {
        const callback = typeof updateInfo === 'function' ? (updateInfo as (w: unknown) => void) : cb;
        const info = typeof updateInfo === 'object' && updateInfo ? updateInfo : {};
        return callApi('windows.update', { windowId, updateInfo: info }, callback);
      },
      remove(windowId: number, cb?: () => void) {
        return callApi('windows.remove', { windowId }, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.contextMenus (missing in Electron 45)
  // -------------------------------------------------------------------------
  if (!chromeObj.contextMenus) {
    let nextMenuSeq = 1;
    chromeObj.contextMenus = {
      ACTION_MENU_TOP_LEVEL_LIMIT: 6,
      onClicked: createChromeEvent('contextMenus.onClicked'),
      create(createProperties: Record<string, unknown>, cb?: () => void) {
        const props =
          createProperties && typeof createProperties === 'object' ? { ...createProperties } : {};
        const id =
          typeof props.id === 'string' && props.id.trim()
            ? props.id.trim()
            : `edzet-cm-${nextMenuSeq++}`;
        props.id = id;
        void callApi('contextMenus.create', props, cb);
        return id;
      },
      update(id: string | number, updateProperties: unknown, cb?: () => void) {
        return callApi('contextMenus.update', { id: String(id), updateProperties }, cb);
      },
      remove(menuItemId: string | number, cb?: () => void) {
        return callApi('contextMenus.remove', { id: String(menuItemId) }, cb);
      },
      removeAll(cb?: () => void) {
        return callApi('contextMenus.removeAll', {}, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.commands (missing in Electron 45)
  // -------------------------------------------------------------------------
  if (!chromeObj.commands) {
    chromeObj.commands = {
      onCommand: createChromeEvent('commands.onCommand'),
      getAll(cb?: (commands: unknown) => void) {
        return callApi('commands.getAll', {}, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.sidePanel (missing in Electron 45)
  // -------------------------------------------------------------------------
  if (!chromeObj.sidePanel) {
    chromeObj.sidePanel = {
      open(options?: unknown, cb?: () => void) {
        const callback = typeof options === 'function' ? (options as () => void) : cb;
        const opts = typeof options === 'object' && options ? options : {};
        return callApi('sidePanel.open', opts, callback);
      },
      setOptions(options?: unknown, cb?: () => void) {
        const callback = typeof options === 'function' ? (options as () => void) : cb;
        const opts = typeof options === 'object' && options ? options : {};
        return callApi('sidePanel.setOptions', opts, callback);
      },
      getOptions(options?: unknown, cb?: (res: unknown) => void) {
        const callback = typeof options === 'function' ? (options as (r: unknown) => void) : cb;
        const opts = typeof options === 'object' && options ? options : {};
        return callApi('sidePanel.getOptions', opts, callback);
      },
      setPanelBehavior(behavior?: unknown, cb?: () => void) {
        const callback = typeof behavior === 'function' ? (behavior as () => void) : cb;
        const opts = typeof behavior === 'object' && behavior ? behavior : {};
        return callApi('sidePanel.setPanelBehavior', opts, callback);
      },
      getPanelBehavior(cb?: (res: unknown) => void) {
        return callApi('sidePanel.getPanelBehavior', {}, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.notifications (missing in Electron 45)
  // -------------------------------------------------------------------------
  if (!chromeObj.notifications) {
    let nextNotifSeq = 1;
    chromeObj.notifications = {
      onClicked: createChromeEvent('notifications.onClicked'),
      onButtonClicked: createChromeEvent('notifications.onButtonClicked'),
      onClosed: createChromeEvent('notifications.onClosed'),
      create(
        idOrOptions: string | Record<string, unknown>,
        optionsOrCb?: Record<string, unknown> | ((id: string) => void),
        cb?: (id: string) => void,
      ) {
        let notifId = '';
        let options: Record<string, unknown> = {};
        let callback: ((id: string) => void) | undefined = cb;
        if (typeof idOrOptions === 'string') {
          notifId = idOrOptions;
          if (typeof optionsOrCb === 'function') {
            callback = optionsOrCb;
          } else if (optionsOrCb && typeof optionsOrCb === 'object') {
            options = optionsOrCb;
          }
        } else if (idOrOptions && typeof idOrOptions === 'object') {
          options = idOrOptions;
          if (typeof optionsOrCb === 'function') {
            callback = optionsOrCb;
          }
        }
        if (!notifId) {
          notifId = `edzet-notif-${nextNotifSeq++}`;
        }
        return callApi('notifications.create', { notificationId: notifId, options }, callback);
      },
      update(notificationId: string, options: unknown, cb?: (wasUpdated: boolean) => void) {
        return callApi('notifications.update', { notificationId, options }, cb);
      },
      clear(notificationId: string, cb?: (wasCleared: boolean) => void) {
        return callApi('notifications.clear', { notificationId }, cb);
      },
      getAll(cb?: (notifications: Record<string, boolean>) => void) {
        return callApi('notifications.getAll', {}, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.privacy (missing in Electron 45 — optional permission in Bitwarden)
  // -------------------------------------------------------------------------
  if (!chromeObj.privacy) {
    const createSetting = (defaultValue: unknown) => ({
      get(_details?: unknown, cb?: (res: unknown) => void) {
        const callback = typeof _details === 'function' ? (_details as (r: unknown) => void) : cb;
        return resolveValue(
          { value: defaultValue, levelOfControl: 'not_controllable' },
          callback,
        );
      },
      set(_details?: unknown, cb?: () => void) {
        const callback = typeof _details === 'function' ? (_details as () => void) : cb;
        return resolveValue(undefined, callback);
      },
      clear(_details?: unknown, cb?: () => void) {
        const callback = typeof _details === 'function' ? (_details as () => void) : cb;
        return resolveValue(undefined, callback);
      },
      onChange: createChromeEvent('privacy.onChange'),
    });

    chromeObj.privacy = {
      services: {
        autofillEnabled: createSetting(true),
        autofillAddressEnabled: createSetting(true),
        autofillCreditCardEnabled: createSetting(true),
        passwordSavingEnabled: createSetting(false),
        safeBrowsingEnabled: createSetting(true),
        searchSuggestEnabled: createSetting(false),
        spellingServiceEnabled: createSetting(false),
        translationServiceEnabled: createSetting(false),
      },
      network: {
        networkPredictionEnabled: createSetting(false),
        webRTCIPHandlingPolicy: createSetting('default'),
      },
      websites: {
        hyperlinkAuditingEnabled: createSetting(false),
        referrersEnabled: createSetting(true),
        thirdPartyCookiesAllowed: createSetting(true),
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.action (bridge action.onClicked so Edzet UI / AI triggers invoke
  // extension listeners in both MV3 service workers and extension frames)
  // -------------------------------------------------------------------------
  const actionObj = (
    chromeObj.action && typeof chromeObj.action === 'object' ? chromeObj.action : {}
  ) as Record<string, unknown>;
  chromeObj.action = actionObj;
  bridgeChromeEvent(actionObj, 'onClicked', 'action.onClicked');
  if (typeof actionObj.setBadgeText !== 'function') {
    actionObj.setBadgeText = (_details?: unknown, cb?: () => void) =>
      resolveValue(undefined, cb);
  }
  if (typeof actionObj.getBadgeText !== 'function') {
    actionObj.getBadgeText = (_details?: unknown, cb?: (text: string) => void) => {
      const callback = typeof _details === 'function' ? (_details as (t: string) => void) : cb;
      return resolveValue('', callback);
    };
  }
  if (typeof actionObj.setBadgeBackgroundColor !== 'function') {
    actionObj.setBadgeBackgroundColor = (_details?: unknown, cb?: () => void) =>
      resolveValue(undefined, cb);
  }
  if (typeof actionObj.setTitle !== 'function') {
    actionObj.setTitle = (_details?: unknown, cb?: () => void) =>
      resolveValue(undefined, cb);
  }
  if (typeof actionObj.getTitle !== 'function') {
    actionObj.getTitle = (_details?: unknown, cb?: (title: string) => void) => {
      const callback = typeof _details === 'function' ? (_details as (t: string) => void) : cb;
      return resolveValue('', callback);
    };
  }
  if (typeof actionObj.setIcon !== 'function') {
    actionObj.setIcon = (_details?: unknown, cb?: () => void) =>
      resolveValue(undefined, cb);
  }
  if (typeof actionObj.enable !== 'function') {
    actionObj.enable = (_tabId?: unknown, cb?: () => void) => {
      const callback = typeof _tabId === 'function' ? (_tabId as () => void) : cb;
      return resolveValue(undefined, callback);
    };
  }
  if (typeof actionObj.disable !== 'function') {
    actionObj.disable = (_tabId?: unknown, cb?: () => void) => {
      const callback = typeof _tabId === 'function' ? (_tabId as () => void) : cb;
      return resolveValue(undefined, callback);
    };
  }

  // -------------------------------------------------------------------------
  // chrome.cookies (missing in Electron 45 — backed strictly by the isolated
  // persist:edzet-* browser session cookies, never app-shell cookies)
  // -------------------------------------------------------------------------
  if (!chromeObj.cookies) {
    chromeObj.cookies = {
      onChanged: createChromeEvent('cookies.onChanged'),
      get(details: unknown, cb?: (cookie: unknown) => void) {
        const opts = typeof details === 'object' && details ? details : {};
        return callApi('cookies.get', opts, cb);
      },
      getAll(
        details?: Record<string, unknown> | ((cookies: unknown[]) => void),
        cb?: (cookies: unknown[]) => void,
      ) {
        const callback = typeof details === 'function' ? details : cb;
        const opts = typeof details === 'object' && details ? details : {};
        return callApi('cookies.getAll', opts, callback);
      },
      set(details: unknown, cb?: (cookie: unknown) => void) {
        const opts = typeof details === 'object' && details ? details : {};
        return callApi('cookies.set', opts, cb);
      },
      remove(details: unknown, cb?: (removed: unknown) => void) {
        const opts = typeof details === 'object' && details ? details : {};
        return callApi('cookies.remove', opts, cb);
      },
      getAllCookieStores(cb?: (stores: unknown[]) => void) {
        return callApi('cookies.getAllCookieStores', {}, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.tabGroups (missing in Electron 45 — virtual per-partition groups)
  // -------------------------------------------------------------------------
  if (!chromeObj.tabGroups) {
    chromeObj.tabGroups = {
      TAB_GROUP_ID_NONE: -1,
      Color: {
        GREY: 'grey',
        BLUE: 'blue',
        RED: 'red',
        YELLOW: 'yellow',
        GREEN: 'green',
        PINK: 'pink',
        PURPLE: 'purple',
        CYAN: 'cyan',
        ORANGE: 'orange',
      },
      onCreated: createChromeEvent('tabGroups.onCreated'),
      onUpdated: createChromeEvent('tabGroups.onUpdated'),
      onRemoved: createChromeEvent('tabGroups.onRemoved'),
      onMoved: createChromeEvent('tabGroups.onMoved'),
      get(groupId: number, cb?: (group: unknown) => void) {
        return callApi('tabGroups.get', { groupId }, cb);
      },
      query(
        queryInfo?: Record<string, unknown> | ((groups: unknown[]) => void),
        cb?: (groups: unknown[]) => void,
      ) {
        const callback = typeof queryInfo === 'function' ? queryInfo : cb;
        const info = typeof queryInfo === 'object' && queryInfo ? queryInfo : {};
        return callApi('tabGroups.query', info, callback);
      },
      update(groupId: number, updateProperties: unknown, cb?: (group: unknown) => void) {
        const props =
          updateProperties && typeof updateProperties === 'object' ? updateProperties : {};
        return callApi('tabGroups.update', { groupId, updateProperties: props }, cb);
      },
      move(groupId: number, moveProperties: unknown, cb?: (group: unknown) => void) {
        const props = moveProperties && typeof moveProperties === 'object' ? moveProperties : {};
        return callApi('tabGroups.move', { groupId, moveProperties: props }, cb);
      },
    };
  }

  // -------------------------------------------------------------------------
  // chrome.storage.session fallback & storage.local.getKeys polyfill
  // -------------------------------------------------------------------------
  const storageObj = (
    chromeObj.storage && typeof chromeObj.storage === 'object' ? chromeObj.storage : {}
  ) as Record<string, unknown>;
  chromeObj.storage = storageObj;
  bridgeChromeEvent(storageObj, 'onChanged', 'storage.onChanged', { forwardToNative: true });

  const nativeSessionStorage = storageObj.session as Record<string, unknown> | undefined;
  if (
    !nativeSessionStorage ||
    typeof nativeSessionStorage.get !== 'function' ||
    typeof nativeSessionStorage.set !== 'function'
  ) {
    storageObj.session = {
      QUOTA_BYTES: 10 * 1024 * 1024,
      onChanged: createChromeEvent('storage.session.onChanged'),
      get(
        keys?: unknown,
        cb?: (items: Record<string, unknown>) => void,
      ) {
        const callback =
          typeof keys === 'function' ? (keys as (items: Record<string, unknown>) => void) : cb;
        const reqKeys = typeof keys === 'function' ? null : keys;
        return callApi('storage.session.get', { keys: reqKeys }, callback);
      },
      set(items: unknown, cb?: () => void) {
        const payload = items && typeof items === 'object' ? items : {};
        return callApi('storage.session.set', { items: payload }, cb);
      },
      remove(keys: unknown, cb?: () => void) {
        return callApi('storage.session.remove', { keys }, cb);
      },
      clear(cb?: () => void) {
        return callApi('storage.session.clear', {}, cb);
      },
      getKeys(cb?: (keys: string[]) => void) {
        return callApi('storage.session.getKeys', {}, cb);
      },
      getBytesInUse(
        keys?: unknown,
        cb?: (bytesInUse: number) => void,
      ) {
        const callback =
          typeof keys === 'function' ? (keys as (bytesInUse: number) => void) : cb;
        const reqKeys = typeof keys === 'function' ? null : keys;
        return callApi('storage.session.getBytesInUse', { keys: reqKeys }, callback);
      },
      setAccessLevel(accessOptions?: unknown, cb?: () => void) {
        const callback = typeof accessOptions === 'function' ? (accessOptions as () => void) : cb;
        const opts = accessOptions && typeof accessOptions === 'object' ? accessOptions : {};
        return callApi('storage.session.setAccessLevel', opts, callback);
      },
    };
  }

  const localStorageArea = storageObj.local as Record<string, unknown> | undefined;
  if (localStorageArea && typeof localStorageArea.get === 'function' && typeof localStorageArea.getKeys !== 'function') {
    const localGet = localStorageArea.get.bind(localStorageArea) as (
      keys: unknown,
      cb?: (items: Record<string, unknown>) => void,
    ) => Promise<Record<string, unknown>> | undefined;
    localStorageArea.getKeys = function getKeys(cb?: (keys: string[]) => void) {
      const promise = new Promise<string[]>((resolve, reject) => {
        try {
          const ret = localGet(null, (items) => {
            resolve(items && typeof items === 'object' ? Object.keys(items) : []);
          });
          if (ret && typeof ret.then === 'function') {
            ret.then(
              (items) => resolve(items && typeof items === 'object' ? Object.keys(items) : []),
              reject,
            );
          }
        } catch (err) {
          reject(err);
        }
      });
      if (typeof cb === 'function') {
        promise.then(
          (keys) => cb(keys),
          () => cb([]),
        );
        return undefined;
      }
      return promise;
    };
  }

  // -------------------------------------------------------------------------
  // chrome.tabs (augment Electron's native tabs API so active webpage tabs
  // are accurately reported while excluding the dedicated extensionPopupView,
  // and create/remove/reload/group/ungroup/getCurrent/captureVisibleTab/events work!)
  // -------------------------------------------------------------------------
  const tabsObj = (
    chromeObj.tabs && typeof chromeObj.tabs === 'object' ? chromeObj.tabs : {}
  ) as Record<string, unknown>;
  chromeObj.tabs = tabsObj;

  if (tabsObj.TAB_ID_NONE === undefined) {
    tabsObj.TAB_ID_NONE = -1;
  }

  bridgeChromeEvent(tabsObj, 'onActivated', 'tabs.onActivated');
  bridgeChromeEvent(tabsObj, 'onUpdated', 'tabs.onUpdated');
  bridgeChromeEvent(tabsObj, 'onRemoved', 'tabs.onRemoved');
  bridgeChromeEvent(tabsObj, 'onAttached', 'tabs.onAttached');

  // Route tabs.query through BrowserTabManager so active webpage tabs are
  // reported with active: true and real webContents.id, never returning the
  // side-panel extensionPopupView as an active webpage tab.
  tabsObj.query = function query(
    queryInfo?: Record<string, unknown> | ((tabs: unknown[]) => void),
    cb?: (tabs: unknown[]) => void,
  ) {
    const callback = typeof queryInfo === 'function' ? queryInfo : cb;
    const info = typeof queryInfo === 'object' && queryInfo ? queryInfo : {};
    return callApi('tabs.query', info, callback);
  };

  const nativeTabsGet = typeof tabsObj.get === 'function'
    ? (tabsObj.get as (...args: unknown[]) => unknown).bind(tabsObj)
    : null;
  tabsObj.get = function get(tabId: number, cb?: (tab: unknown) => void) {
    const promise = Promise.resolve(transport.invoke('tabs.get', { tabId })).then((tab) => {
      if (tab) return tab;
      if (nativeTabsGet) {
        return new Promise((resolve) => {
          try {
            const ret = nativeTabsGet(tabId, (nativeTab: unknown) => resolve(nativeTab));
            if (ret && typeof (ret as Promise<unknown>).then === 'function') {
              (ret as Promise<unknown>).then(resolve, () => resolve(undefined));
            }
          } catch {
            resolve(undefined);
          }
        });
      }
      return undefined;
    });
    if (typeof cb === 'function') {
      promise.then(
        (res) => cb(res),
        () => cb(undefined),
      );
      return undefined;
    }
    return promise;
  };

  if (!tabsObj.getCurrent) {
    tabsObj.getCurrent = function getCurrent(cb?: (tab: unknown) => void) {
      return callApi('tabs.getCurrent', {}, cb);
    };
  }

  tabsObj.create = function create(
    createProperties: Record<string, unknown> | ((tab: unknown) => void),
    cb?: (tab: unknown) => void,
  ) {
    const callback = typeof createProperties === 'function' ? createProperties : cb;
    const props =
      typeof createProperties === 'object' && createProperties ? createProperties : {};
    return callApi('tabs.create', props, callback);
  };

  tabsObj.update = function update(
    tabIdOrProps: number | Record<string, unknown>,
    updatePropsOrCb?: Record<string, unknown> | ((tab: unknown) => void),
    cb?: (tab: unknown) => void,
  ) {
    let tabId: number | undefined;
    let updateProperties: Record<string, unknown> = {};
    let callback = cb;
    if (typeof tabIdOrProps === 'number') {
      tabId = tabIdOrProps;
      if (typeof updatePropsOrCb === 'function') {
        callback = updatePropsOrCb;
      } else if (updatePropsOrCb && typeof updatePropsOrCb === 'object') {
        updateProperties = updatePropsOrCb;
      }
    } else if (tabIdOrProps && typeof tabIdOrProps === 'object') {
      updateProperties = tabIdOrProps;
      if (typeof updatePropsOrCb === 'function') {
        callback = updatePropsOrCb;
      }
    }
    return callApi('tabs.update', { tabId, updateProperties }, callback);
  };

  tabsObj.reload = function reload(
    tabIdOrProps?: number | Record<string, unknown> | (() => void),
    reloadPropsOrCb?: Record<string, unknown> | (() => void),
    cb?: () => void,
  ) {
    let tabId: number | undefined;
    let reloadProperties: Record<string, unknown> = {};
    let callback = cb;
    if (typeof tabIdOrProps === 'function') {
      callback = tabIdOrProps;
    } else if (typeof tabIdOrProps === 'number') {
      tabId = tabIdOrProps;
      if (typeof reloadPropsOrCb === 'function') {
        callback = reloadPropsOrCb;
      } else if (reloadPropsOrCb && typeof reloadPropsOrCb === 'object') {
        reloadProperties = reloadPropsOrCb;
      }
    } else if (tabIdOrProps && typeof tabIdOrProps === 'object') {
      reloadProperties = tabIdOrProps;
      if (typeof reloadPropsOrCb === 'function') {
        callback = reloadPropsOrCb;
      }
    }
    return callApi('tabs.reload', { tabId, reloadProperties }, callback);
  };

  tabsObj.remove = function remove(tabIds: number | number[], cb?: () => void) {
    const ids = Array.isArray(tabIds) ? tabIds : [tabIds];
    return callApi('tabs.remove', { tabIds: ids }, cb);
  };

  tabsObj.group = function group(
    options: Record<string, unknown>,
    cb?: (groupId: number) => void,
  ) {
    const opts = options && typeof options === 'object' ? options : {};
    return callApi('tabs.group', opts, cb);
  };

  tabsObj.ungroup = function ungroup(tabIds: number | number[], cb?: () => void) {
    const ids = Array.isArray(tabIds) ? tabIds : [tabIds];
    return callApi('tabs.ungroup', { tabIds: ids }, cb);
  };

  tabsObj.captureVisibleTab = function captureVisibleTab(
    windowIdOrOpts?: number | Record<string, unknown> | ((dataUrl: string) => void),
    optsOrCb?: Record<string, unknown> | ((dataUrl: string) => void),
    cb?: (dataUrl: string) => void,
  ) {
    let windowId: number | undefined;
    let options: Record<string, unknown> = {};
    let callback = cb;
    if (typeof windowIdOrOpts === 'function') {
      callback = windowIdOrOpts;
    } else if (typeof windowIdOrOpts === 'number') {
      windowId = windowIdOrOpts;
      if (typeof optsOrCb === 'function') {
        callback = optsOrCb;
      } else if (optsOrCb && typeof optsOrCb === 'object') {
        options = optsOrCb;
      }
    } else if (windowIdOrOpts && typeof windowIdOrOpts === 'object') {
      options = windowIdOrOpts;
      if (typeof optsOrCb === 'function') {
        callback = optsOrCb;
      }
    }
    return callApi('tabs.captureVisibleTab', { windowId, options }, callback);
  };

  // -------------------------------------------------------------------------
  // chrome.extension.getViews (used by Bitwarden popup and legacy checks)
  // -------------------------------------------------------------------------
  const extObj = (
    chromeObj.extension && typeof chromeObj.extension === 'object' ? chromeObj.extension : {}
  ) as Record<string, unknown>;
  chromeObj.extension = extObj;
  if (!extObj.getViews) {
    extObj.getViews = function getViews(fetchProperties?: { type?: string }) {
      if (typeof g.window === 'undefined') {
        return [];
      }
      const reqType = fetchProperties?.type;
      if (!reqType || reqType === 'popup' || reqType === 'tab') {
        return [g.window];
      }
      return [];
    };
  }

  return true;
}

// Execute immediately when loaded by Electron as a preload script for
// `chrome-extension://*` service-worker or frame contexts.
if (
  typeof contextBridge !== 'undefined' &&
  typeof contextBridge.executeInMainWorld === 'function' &&
  typeof ipcRenderer !== 'undefined'
) {
  const eventListeners = new Set<(eventName: string, args: unknown[]) => void>();

  ipcRenderer.on(
    EXTENSION_EVENT_IPC_CHANNEL,
    (_event: Electron.IpcRendererEvent, eventName: unknown, args: unknown) => {
      const name = typeof eventName === 'string' ? eventName : '';
      if (!name) return;
      const list = Array.isArray(args) ? args : [];
      for (const listener of Array.from(eventListeners)) {
        try {
          listener(name, list);
        } catch {
          // ignore
        }
      }
    },
  );

  const transport: ExtensionApiTransport = {
    invoke: (method: string, params?: unknown) =>
      ipcRenderer.invoke(EXTENSION_API_IPC_CHANNEL, String(method ?? ''), params),
    onEvent: (listener: (eventName: string, args: unknown[]) => void) => {
      if (typeof listener === 'function') {
        eventListeners.add(listener);
      }
    },
  };

  try {
    contextBridge.executeInMainWorld({
      func: installChromeExtensionApiBridgeInMainWorld,
      args: [transport],
    });
  } catch (err) {
    console.error(
      '[edzet] Failed to install Chrome Extension API bridge in main world:',
      err instanceof Error ? err.message : String(err),
    );
  }
}
