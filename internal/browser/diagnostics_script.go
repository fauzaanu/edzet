package browser

import _ "embed"

// DiagnosticBindingName is the CDP Runtime.addBinding callback name invoked by
// diagnostics.js to report sanitized compatibility failures.
const DiagnosticBindingName = "__edzetDiagnosticEvent"

//go:embed diagnostics.js
var diagnosticsJS string

// DiagnosticsScript returns the idempotent page-world compatibility observer
// JavaScript shared by both Chromium (CDP) and macOS WebKit (WKWebView).
func DiagnosticsScript() string {
	return diagnosticsJS
}

// DirtyFormCheckScript returns a read-only JavaScript IIFE that detects
// modified form fields, edited contenteditable elements, and registered
// beforeunload handlers without ever reading or returning any field values.
func DirtyFormCheckScript() string {
	return `(() => {
  let fieldCount = 0;
  try {
    const inputs = document.querySelectorAll('input, textarea, select');
    for (let i = 0; i < inputs.length; i++) {
      const el = inputs[i];
      if (el.disabled) continue;
      const tag = el.tagName;
      if (tag === 'INPUT') {
        const type = (el.type || 'text').toLowerCase();
        if (type === 'hidden' || type === 'submit' || type === 'button' || type === 'reset' || type === 'image') {
          continue;
        }
        if (type === 'checkbox' || type === 'radio') {
          if (el.checked !== el.defaultChecked) fieldCount++;
        } else if (type === 'file') {
          if (el.files && el.files.length > 0) fieldCount++;
        } else if (el.value !== el.defaultValue) {
          fieldCount++;
        }
      } else if (tag === 'TEXTAREA') {
        if (el.value !== el.defaultValue) fieldCount++;
      } else if (tag === 'SELECT') {
        const opts = el.options;
        if (el.multiple) {
          let changed = false;
          for (let j = 0; j < opts.length; j++) {
            if (opts[j].selected !== opts[j].defaultSelected) {
              changed = true;
              break;
            }
          }
          if (changed) fieldCount++;
        } else if (opts.length > 0) {
          let defaultIdx = -1;
          for (let j = 0; j < opts.length; j++) {
            if (opts[j].defaultSelected) defaultIdx = j;
          }
          if (defaultIdx === -1) {
            for (let j = 0; j < opts.length; j++) {
              const o = opts[j];
              const optgroupDisabled = o.parentElement && o.parentElement.tagName === 'OPTGROUP' && o.parentElement.disabled;
              if (!o.disabled && !optgroupDisabled) {
                defaultIdx = j;
                break;
              }
            }
          }
          if (el.selectedIndex !== defaultIdx) fieldCount++;
        }
      }
    }
    const editables = document.querySelectorAll('[contenteditable="true"], [contenteditable=""]');
    for (let i = 0; i < editables.length; i++) {
      const ed = editables[i];
      if (!ed || !ed.isConnected) continue;
      const text = (ed.textContent || '').trim();
      if (text.length > 0 && ed.dataset && ed.dataset.edzetInitialLen !== undefined) {
        if (String(text.length) !== ed.dataset.edzetInitialLen) fieldCount++;
      } else if (ed === document.activeElement && text.length > 0) {
        fieldCount++;
      }
    }
  } catch (_) {}
  const hasBeforeUnload = Boolean(window.__edzetHasBeforeUnload || typeof window.onbeforeunload === 'function');
  return {
    dirty: fieldCount > 0 || hasBeforeUnload,
    fieldCount: fieldCount,
    hasBeforeUnload: hasBeforeUnload
  };
})()`
}

// MediaHealthCheckScript returns a read-only JavaScript IIFE that checks whether
// any visible <video> or <audio> element on the page is currently playing or
// has reached HAVE_CURRENT_DATA (readyState >= 2) without error.
func MediaHealthCheckScript() string {
	return `(() => {
  if (typeof window.__edzetDiagnosticsCheckMediaHealth === 'function') {
    return window.__edzetDiagnosticsCheckMediaHealth();
  }
  let playingCount = 0;
  let readyCount = 0;
  try {
    const videos = document.querySelectorAll('video');
    for (let i = 0; i < videos.length; i++) {
      const v = videos[i];
      if (!v || !v.isConnected) continue;
      const style = window.getComputedStyle(v);
      if (!style || style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') continue;
      const r = v.getBoundingClientRect();
      if (r.width <= 64 && r.height <= 64) continue;
      if (!v.error && v.readyState >= 2 && (v.videoWidth > 0 || !v.paused)) {
        readyCount++;
        if (!v.paused && !v.ended) playingCount++;
      }
    }
  } catch (_) {}
  return { playingCount, readyCount };
})()`
}
