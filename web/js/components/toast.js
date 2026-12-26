import { el } from "../dom.js";

const DEFAULT_DURATION_MS = 4000;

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
  }, "x");

  const toast = el("div", {
    class: `toast toast--${kind}`,
    role: kind === "error" ? "alert" : "status",
  },
    el("span", null, String(message)),
    closeBtn,
  );

  root.appendChild(toast);
  if (durationMs > 0) {
    window.setTimeout(dismiss, durationMs);
  }
}
