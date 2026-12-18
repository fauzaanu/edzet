(() => {
  if (window.__edzetDiagnosticsInstalled) {
    return;
  }
  window.__edzetDiagnosticsInstalled = true;

  const DEBOUNCE_MS = 1500;
  const PROPRIETARY_CODEC_RE = /(?:avc1|avc3|h264|hvc1|hev1|hevc|mp4a|aac|ec-3|ac-3)/i;
  const CODEC_TOKEN_RE = /(?:avc1|avc3|hvc1|hev1|mp4a|av01|vp09|vp9|vp8|opus|vorbis|ac-3|ec-3|aac)[a-zA-Z0-9._-]*/gi;

  let beforeUnloadCount = 0;
  window.__edzetHasBeforeUnload = false;

  // Track beforeunload listener registration so dirty-form checks see it without
  // executing any page handler or reading form values.
  try {
    const origAdd = window.addEventListener.bind(window);
    const origRemove = window.removeEventListener.bind(window);
    window.addEventListener = function (type, listener, options) {
      if (typeof type === 'string' && type.toLowerCase() === 'beforeunload' && listener) {
        beforeUnloadCount++;
        window.__edzetHasBeforeUnload = true;
      }
      return origAdd(type, listener, options);
    };
    window.removeEventListener = function (type, listener, options) {
      if (typeof type === 'string' && type.toLowerCase() === 'beforeunload' && listener) {
        beforeUnloadCount = Math.max(0, beforeUnloadCount - 1);
        window.__edzetHasBeforeUnload = beforeUnloadCount > 0 || typeof window.onbeforeunload === 'function';
      }
      return origRemove(type, listener, options);
    };
  } catch (_) {}

  function sendEvent(payload) {
    try {
      const json = JSON.stringify(payload);
      if (typeof window.__edzetDiagnosticEvent === 'function') {
        window.__edzetDiagnosticEvent(json);
        return;
      }
      if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.edzetDiag) {
        window.webkit.messageHandlers.edzetDiag.postMessage(json);
      }
    } catch (_) {}
  }

  function sanitizeOrigin(rawUrl) {
    if (!rawUrl || typeof rawUrl !== 'string') return '';
    try {
      const u = new URL(rawUrl, window.location.href);
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return '';
      return u.protocol + '//' + u.host.toLowerCase();
    } catch (_) {
      return '';
    }
  }

  function extractCodecs(text) {
    if (!text || typeof text !== 'string') return [];
    const found = text.match(CODEC_TOKEN_RE);
    if (!found) return [];
    const uniq = [];
    for (let i = 0; i < found.length && uniq.length < 8; i++) {
      const tok = found[i].slice(0, 48);
      if (uniq.indexOf(tok) === -1) uniq.push(tok);
    }
    return uniq;
  }

  function isHiddenOrTinyVideo(el) {
    if (!el || el.tagName !== 'VIDEO') return false;
    if (!el.isConnected) return true;
    try {
      const style = window.getComputedStyle(el);
      if (!style || style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') {
        return true;
      }
      const rect = el.getBoundingClientRect();
      if (rect.width <= 64 && rect.height <= 64) {
        return true;
      }
    } catch (_) {
      return false;
    }
    return false;
  }

  function checkMediaHealth() {
    let playingCount = 0;
    let readyCount = 0;
    let visibleVideoCount = 0;
    let failedCount = 0;
    try {
      const videos = document.querySelectorAll('video');
      for (let i = 0; i < videos.length; i++) {
        const v = videos[i];
        const hidden = isHiddenOrTinyVideo(v);
        if (!hidden) {
          visibleVideoCount++;
          if (!v.error && v.readyState >= 2) {
            if (v.videoWidth > 0 || !v.paused) {
              readyCount++;
            }
            if (!v.paused && !v.ended) {
              playingCount++;
            }
          }
          if (v.error && (v.error.code === 3 || v.error.code === 4)) {
            failedCount++;
          }
        }
      }
      const audios = document.querySelectorAll('audio');
      for (let i = 0; i < audios.length; i++) {
        const a = audios[i];
        if (!a.error && a.readyState >= 2 && !a.paused && !a.ended) {
          playingCount++;
          readyCount++;
        }
        if (a.error && (a.error.code === 3 || a.error.code === 4)) {
          failedCount++;
        }
      }
    } catch (_) {}
    return {
      playingCount: playingCount,
      readyCount: readyCount,
      visibleVideoCount: visibleVideoCount,
      failedCount: failedCount
    };
  }

  window.__edzetDiagnosticsCheckMediaHealth = checkMediaHealth;

  let mediaTimer = null;
  let pendingMedia = null;
  let emeTimer = null;
  let pendingEME = null;
  let emeSucceeded = false;

  function scheduleMediaFailure(candidate) {
    if (!pendingMedia) {
      pendingMedia = candidate;
    } else {
      if (candidate.unsupportedCodecs && candidate.unsupportedCodecs.length) {
        const merged = pendingMedia.unsupportedCodecs || [];
        for (let i = 0; i < candidate.unsupportedCodecs.length; i++) {
          const c = candidate.unsupportedCodecs[i];
          if (merged.indexOf(c) === -1 && merged.length < 8) merged.push(c);
        }
        pendingMedia.unsupportedCodecs = merged;
      }
      if (!pendingMedia.codec && candidate.codec) pendingMedia.codec = candidate.codec;
      if (!pendingMedia.mimeType && candidate.mimeType) pendingMedia.mimeType = candidate.mimeType;
      if (!pendingMedia.mediaOrigin && candidate.mediaOrigin) pendingMedia.mediaOrigin = candidate.mediaOrigin;
      if (!pendingMedia.mediaErrorCode && candidate.mediaErrorCode) pendingMedia.mediaErrorCode = candidate.mediaErrorCode;
      if (candidate.kind === 'media_unsupported_codec') {
        pendingMedia.kind = candidate.kind;
      }
    }
    if (mediaTimer !== null) return;
    mediaTimer = window.setTimeout(() => {
      mediaTimer = null;
      const toSend = pendingMedia;
      pendingMedia = null;
      if (!toSend) return;
      const health = checkMediaHealth();
      // False-positive guard: suppress if any visible video recovered/played via a fallback codec.
      if (health.playingCount > 0 || health.readyCount > 0) {
        return;
      }
      toSend.failedMediaCount = Math.max(health.failedCount, toSend.failedMediaCount || 1);
      toSend.playingMediaCount = health.playingCount;
      sendEvent(toSend);
    }, DEBOUNCE_MS);
  }

  // 1. Observe <video> / <audio> and child <source> playback errors in capture phase.
  document.addEventListener('error', function (evt) {
    try {
      const target = evt && evt.target;
      if (!target || !target.tagName) return;
      const tag = target.tagName.toUpperCase();

      if (tag === 'SOURCE') {
        const parent = target.parentElement;
        if (!parent) return;
        const pTag = parent.tagName ? parent.tagName.toUpperCase() : '';
        if (pTag !== 'VIDEO' && pTag !== 'AUDIO') return;
        if (pTag === 'VIDEO' && isHiddenOrTinyVideo(parent)) return;
        const srcType = typeof target.type === 'string' ? target.type : '';
        const srcOrigin = sanitizeOrigin(target.src || parent.currentSrc || parent.src);
        window.setTimeout(() => {
          if (parent.readyState === 0 && parent.networkState === 3) {
            const codecs = extractCodecs(srcType);
            scheduleMediaFailure({
              kind: 'media_unsupported_codec',
              severity: 'error',
              summary: 'Media source failed to load with an unsupported format or codec.',
              codec: codecs[0] || '',
              mimeType: srcType.slice(0, 80),
              mediaOrigin: srcOrigin,
              mediaErrorCode: 4,
              unsupportedCodecs: codecs,
              failedMediaCount: 1
            });
          }
        }, 150);
        return;
      }

      if (tag !== 'VIDEO' && tag !== 'AUDIO') return;
      if (tag === 'VIDEO' && isHiddenOrTinyVideo(target)) return;

      const mediaErr = target.error;
      if (!mediaErr) return;
      const code = mediaErr.code;
      if (code !== 3 && code !== 4) return;
      if (code === 4 && !(target.readyState === 0 && target.networkState === 3)) {
        return;
      }

      const rawMsg = typeof mediaErr.message === 'string' ? mediaErr.message : '';
      const isUnsupported = code === 4 || /DEMUXER_ERROR_NO_SUPPORTED_STREAMS|DECODER_ERROR_NOT_SUPPORTED|no supported streams|not supported/i.test(rawMsg);
      const kind = isUnsupported ? 'media_unsupported_codec' : 'media_decode_error';
      const codecs = extractCodecs(rawMsg);
      scheduleMediaFailure({
        kind: kind,
        severity: 'error',
        summary: rawMsg ? rawMsg.slice(0, 220) : (kind === 'media_decode_error' ? 'Media playback failed due to a decode error.' : 'Media playback failed because the format or codec is unsupported.'),
        codec: codecs[0] || '',
        mediaOrigin: sanitizeOrigin(target.currentSrc || target.src),
        mediaErrorCode: code,
        unsupportedCodecs: codecs,
        failedMediaCount: 1
      });
    } catch (_) {}
  }, true);

  // 2. Observe MediaSource.prototype.addSourceBuffer NotSupportedError for proprietary codecs.
  // Never hooks canPlayType or MediaSource.isTypeSupported probes.
  try {
    if (typeof window.MediaSource === 'function' && window.MediaSource.prototype && typeof window.MediaSource.prototype.addSourceBuffer === 'function') {
      const origAddSourceBuffer = window.MediaSource.prototype.addSourceBuffer;
      window.MediaSource.prototype.addSourceBuffer = function (mimeType) {
        try {
          return origAddSourceBuffer.apply(this, arguments);
        } catch (err) {
          try {
            const typeStr = typeof mimeType === 'string' ? mimeType : '';
            const isNotSupported = err && (err.name === 'NotSupportedError' || /not\s*supported|unsupported/i.test(String(err.message || err)));
            if (isNotSupported && PROPRIETARY_CODEC_RE.test(typeStr)) {
              const codecs = extractCodecs(typeStr);
              scheduleMediaFailure({
                kind: 'media_unsupported_codec',
                severity: 'error',
                summary: 'MediaSource rejected a proprietary media codec.',
                codec: codecs[0] || '',
                mimeType: typeStr.slice(0, 80),
                unsupportedCodecs: codecs,
                failedMediaCount: 1
              });
            }
          } catch (_) {}
          throw err;
        }
      };
    }
  } catch (_) {}

  // 3. Observe EME navigator.requestMediaKeySystemAccess failures on pages with media elements.
  try {
    if (navigator && typeof navigator.requestMediaKeySystemAccess === 'function') {
      const origRequestEME = navigator.requestMediaKeySystemAccess.bind(navigator);
      navigator.requestMediaKeySystemAccess = function (keySystem, configs) {
        return origRequestEME(keySystem, configs).then(
          function (access) {
            emeSucceeded = true;
            if (emeTimer !== null) {
              window.clearTimeout(emeTimer);
              emeTimer = null;
              pendingEME = null;
            }
            return access;
          },
          function (err) {
            try {
              const hasMedia = document.querySelector('video, audio') !== null;
              if (hasMedia && !emeSucceeded) {
                const ks = typeof keySystem === 'string' ? keySystem.slice(0, 64) : '';
                pendingEME = {
                  kind: 'eme_unsupported',
                  severity: 'warning',
                  summary: ks ? ('Encrypted media key system unsupported (' + ks + ').') : 'Encrypted media playback (DRM/EME) is unsupported.',
                  codec: ks
                };
                if (emeTimer === null) {
                  emeTimer = window.setTimeout(() => {
                    emeTimer = null;
                    const ev = pendingEME;
                    pendingEME = null;
                    if (!ev || emeSucceeded) return;
                    const health = checkMediaHealth();
                    if (health.playingCount > 0 || health.readyCount > 0) return;
                    sendEvent(ev);
                  }, DEBOUNCE_MS);
                }
              }
            } catch (_) {}
            throw err;
          }
        );
      };
    }
  } catch (_) {}

  // 4. Observe WebGL context creation errors.
  document.addEventListener('webglcontextcreationerror', function (evt) {
    try {
      const statusMsg = evt && typeof evt.statusMessage === 'string' ? evt.statusMessage.slice(0, 160) : '';
      sendEvent({
        kind: 'webgl_unavailable',
        severity: 'warning',
        summary: statusMsg ? ('WebGL context creation failed: ' + statusMsg) : 'WebGL context creation failed on this page.'
      });
    } catch (_) {}
  }, true);
})();
