import { el } from "../dom.js";

const DEFAULT_DURATION_MS = 4000;
const MAX_TOASTS = 5;

export function showToast(message, kind = "info", durationMs = DEFAULT_DURATION_MS) {
  const root = document.getElementById("toast-root");
  if (!root || !message) return;

  const dismiss = () => {
    if (toast.parentNode) {
      toast.parentNode.removeChild(toast);
    }
  };

  const closeBtn = el("button", {
    class: "toast__close",
    type: "button",
    "aria-label": "Dismiss notification",
    onClick: dismiss,
  }, "\u00d7");

  const toast = el("div", {
    class: `toast toast--${kind}`,
    role: kind === "error" ? "alert" : "status",
  },
    el("span", null, String(message)),
    closeBtn,
  );

  while (root.childElementCount >= MAX_TOASTS && root.firstChild) {
    root.removeChild(root.firstChild);
  }
  root.appendChild(toast);
  if (durationMs > 0) {
    window.setTimeout(dismiss, durationMs);
  }
}
