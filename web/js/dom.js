export function clear(node) {
  if (!node) return;
  while (node.firstChild) {
    node.removeChild(node.firstChild);
  }
}

export function setText(node, text) {
  if (!node) return;
  node.textContent = text == null ? "" : String(text);
}

export function el(tag, attrs = null, ...children) {
  const node = document.createElement(tag);
  if (attrs) {
    for (const [key, value] of Object.entries(attrs)) {
      if (value == null || value === false) continue;
      if (key === "class" || key === "className") {
        node.className = String(value);
      } else if (key === "text") {
        node.textContent = String(value);
      } else if (key === "dataset" && typeof value === "object") {
        for (const [dKey, dVal] of Object.entries(value)) {
          if (dVal != null) {
            node.dataset[dKey] = String(dVal);
          }
        }
      } else if (key.startsWith("on") && typeof value === "function") {
        const eventName = key.slice(2).toLowerCase();
        node.addEventListener(eventName, value);
      } else if (key === "checked" || key === "disabled" || key === "selected" || key === "required" || key === "autofocus") {
        node[key] = Boolean(value);
      } else if (key === "value") {
        node.value = String(value);
      } else if (key.toLowerCase() === "style") {
        // Inline styles are intentionally ignored to honor style-src 'self'.
        continue;
      } else if (value === true) {
        node.setAttribute(key, "");
      } else {
        node.setAttribute(key, String(value));
      }
    }
  }
  appendChildren(node, children);
  return node;
}

function appendChildren(parent, children) {
  for (const child of children) {
    if (child == null || child === false) continue;
    if (Array.isArray(child)) {
      appendChildren(parent, child);
    } else if (child instanceof Node) {
      parent.appendChild(child);
    } else {
      parent.appendChild(document.createTextNode(String(child)));
    }
  }
}

export function avatarBadge(displayName, avatarColor, sizeClass = "") {
  const label = (displayName || "?").trim();
  const initial = label ? label.slice(0, 1).toUpperCase() : "?";
  const cls = sizeClass ? `avatar ${sizeClass}` : "avatar";
  return el("span", {
    class: cls,
    "aria-hidden": "true",
    dataset: avatarColor ? { avatarColor } : undefined,
  }, initial);
}
