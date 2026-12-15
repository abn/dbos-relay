// JsonViewer component for formatted payload inspection with Raw/Decoded toggle,
// expansion, and opaque payload labeling for non-JSON serialization formats.

export function renderJsonViewer(data, title = "") {
  if (data === undefined || data === null || data === "") {
    return `<div class="json-viewer empty"><em>No data</em></div>`;
  }

  const payload = analyzePayload(data);

  if (payload.kind === "opaque") {
    return renderOpaqueViewer(payload, title);
  }

  let formatted = "";
  const raw = payload.raw;

  if (payload.kind === "json") {
    formatted = syntaxHighlight(JSON.stringify(payload.value, null, 2));
  } else {
    formatted = `<span class="json-string">${escapeHtml(payload.text)}</span>`;
  }

  const id = "json-" + Math.random().toString(36).substring(2, 9);

  return `
    <div class="json-viewer" id="${id}">
      <div class="json-header">
        <div class="json-header-left">
          <span class="json-title">${escapeHtml(title)}</span>
          <div class="json-segment-group" role="group" aria-label="Format mode">
            <button class="json-segment-btn active" data-json-mode="decoded" data-target-id="${id}" type="button">Decoded</button>
            <button class="json-segment-btn" data-json-mode="raw" data-target-id="${id}" type="button">Raw</button>
          </div>
        </div>
        <div class="json-header-right">
          <button class="btn btn-xs btn-secondary" data-action="expandPayload" data-payload-title="${escapeHtml(title)}" data-payload-raw="${escapeHtml(raw)}" type="button" title="Expand to fullscreen modal">
            <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg>
            <span style="margin-left:4px;">Expand</span>
          </button>
          <button class="btn btn-xs btn-secondary copy-btn" data-copy="${escapeHtml(raw)}" type="button">Copy</button>
        </div>
      </div>
      <pre class="json-content"><code class="json-view-decoded">${formatted}</code><code class="json-view-raw" style="display:none;">${escapeHtml(raw)}</code></pre>
    </div>
  `;
}

export function analyzePayload(data) {
  if (typeof data === "string") {
    try {
      const parsed = JSON.parse(data);
      if (typeof parsed === "string") {
        const opaque = detectOpaquePayload(parsed);
        if (opaque) return opaque;
      }
      return { kind: "json", value: parsed, raw: data };
    } catch {
      const opaque = detectOpaquePayload(data);
      if (opaque) return opaque;
      return { kind: "text", text: data, raw: data };
    }
  }

  return { kind: "json", value: data, raw: JSON.stringify(data, null, 2) };
}

function detectOpaquePayload(value) {
  if (typeof value !== "string" || value.length < 8) return null;
  if (value.length % 4 !== 0 || !/^[A-Za-z0-9+/]+={0,2}$/.test(value)) return null;

  let prefix = "";
  try {
    prefix = atob(value.slice(0, Math.min(value.length, 16)));
  } catch {
    return null;
  }

  if (prefix.length >= 2 && prefix.charCodeAt(0) === 0x80) {
    const protocol = prefix.charCodeAt(1);
    if (protocol >= 2 && protocol <= 5) {
      const padding = value.endsWith("==") ? 2 : value.endsWith("=") ? 1 : 0;
      const bytes = (value.length / 4) * 3 - padding;
      return {
        kind: "opaque",
        format: "Python pickle",
        encoding: `base64 encoded, protocol ${protocol}`,
        sizeLabel: formatByteSize(bytes),
        charCountLabel: value.length.toLocaleString(),
        note: "Relay does not deserialize Python pickle payloads. Return JSON from the step to inspect its fields here.",
        payload: value,
      };
    }
  }

  return null;
}

function renderOpaqueViewer(payload, title) {
  return `
    <div class="json-viewer json-viewer-opaque">
      <div class="json-header">
        <div class="json-header-left">
          <span class="json-title">${escapeHtml(title)}</span>
          <span class="badge badge-neutral">${escapeHtml(payload.format)}</span>
        </div>
        <div class="json-header-right">
          <button class="btn btn-xs btn-secondary" data-action="expandPayload" data-payload-title="${escapeHtml(title)}" data-payload-raw="${escapeHtml(payload.payload)}" type="button" title="Expand to fullscreen modal">
            <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg>
            <span style="margin-left:4px;">Expand</span>
          </button>
          <button class="btn btn-xs btn-secondary copy-btn" data-copy="${escapeHtml(payload.payload)}" type="button">Copy</button>
        </div>
      </div>
      <div class="opaque-summary">
        <div class="opaque-fact">
          <span class="opaque-fact-label">Encoding</span>
          <span class="opaque-fact-value">${escapeHtml(payload.encoding)}</span>
        </div>
        <div class="opaque-fact">
          <span class="opaque-fact-label">Size</span>
          <span class="opaque-fact-value">${escapeHtml(payload.sizeLabel)} (${escapeHtml(payload.charCountLabel)} base64 chars)</span>
        </div>
      </div>
      <p class="opaque-note">${escapeHtml(payload.note)}</p>
      <details class="opaque-raw-details">
        <summary>Show raw payload</summary>
        <pre class="json-content opaque-raw"><code>${escapeHtml(payload.payload)}</code></pre>
      </details>
    </div>
  `;
}

function formatByteSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(kb >= 100 ? 0 : 1)} KB`;
  return `${(kb / 1024).toFixed(1)} MB`;
}

function syntaxHighlight(json) {
  const escaped = escapeHtml(json);
  return escaped.replace(
    /("(\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d*)?(?:[eE][+\\-]?\d+)?)/g,
    (match) => {
      let cls = "json-number";
      if (/^"/.test(match)) {
        if (/:$/.test(match)) {
          cls = "json-key";
        } else {
          cls = "json-string";
        }
      } else if (/true|false/.test(match)) {
        cls = "json-boolean";
      } else if (/null/.test(match)) {
        cls = "json-null";
      }
      return `<span class="${cls}">${match}</span>`;
    }
  );
}

function escapeHtml(str) {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#039;");
}
