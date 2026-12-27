import * as api from "../api.js";
import { clear, el, setText } from "../dom.js";
import { iconBrandMark } from "../icons.js";

export function renderLogin(containerEl, { onSuccess }) {
  clear(containerEl);

  const errorBox = el("div", {
    class: "error-banner",
    role: "alert",
    hidden: true,
  });

  const usernameInput = el("input", {
    id: "login-username",
    class: "input",
    type: "text",
    name: "username",
    autocomplete: "username",
    placeholder: "Enter username",
    required: true,
    autofocus: true,
  });

  const passwordInput = el("input", {
    id: "login-password",
    class: "input",
    type: "password",
    name: "password",
    autocomplete: "current-password",
    placeholder: "Enter password",
    required: true,
  });

  const submitBtn = el("button", {
    class: "btn btn--primary btn--shimmer btn--block",
    type: "submit",
  }, "Sign in");

  const form = el("form", {
    class: "login-form",
    onSubmit: async (event) => {
      event.preventDefault();
      errorBox.hidden = true;
      setText(errorBox, "");

      const username = usernameInput.value.trim();
      const password = passwordInput.value;
      if (!username || !password) {
        errorBox.hidden = false;
        setText(errorBox, "Please enter both username and password.");
        return;
      }

      submitBtn.disabled = true;
      setText(submitBtn, "Signing in...");
      try {
        const res = await api.login(username, password);
        if (onSuccess) {
          await onSuccess(res.user);
        }
      } catch (err) {
        errorBox.hidden = false;
        setText(errorBox, err?.message || "Sign in failed. Please try again.");
      } finally {
        submitBtn.disabled = false;
        setText(submitBtn, "Sign in");
      }
    },
  },
    errorBox,
    el("div", { class: "form-field" },
      el("label", { class: "form-field__label", for: "login-username" }, "Username"),
      usernameInput,
    ),
    el("div", { class: "form-field" },
      el("label", { class: "form-field__label", for: "login-password" }, "Password"),
      passwordInput,
    ),
    submitBtn,
  );

  const view = el("main", { class: "login-view" },
    el("section", { class: "card login-card" },
      el("div", { class: "login-card__header" },
        el("div", { class: "login-card__brand" },
          el("span", { class: "topbar__logo-wrap", "aria-hidden": "true" }, iconBrandMark(40)),
          el("h1", { class: "login-card__title" }, "spiel"),
        ),
        el("p", { class: "login-card__subtitle" }, "Private browser game nights and daily challenges."),
      ),
      form,
    ),
  );

  containerEl.appendChild(view);
  return () => clear(containerEl);
}
