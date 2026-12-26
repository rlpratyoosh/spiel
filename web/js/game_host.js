import { clear, el } from "./dom.js";

function ensureThemeStylesheet(slug) {
  const id = `spiel-theme-${slug}`;
  if (document.getElementById(id)) {
    return;
  }
  const link = el("link", {
    id,
    rel: "stylesheet",
    href: `/games/${encodeURIComponent(slug)}/theme.css`,
  });
  document.head.appendChild(link);
}

export async function mountGame(containerEl, slug, ctx) {
  clear(containerEl);
  document.documentElement.setAttribute("data-game", slug);
  containerEl.setAttribute("data-game", slug);
  ensureThemeStylesheet(slug);

  const mod = await import(`/games/${encodeURIComponent(slug)}/game.js`);
  const plugin = mod?.default;
  if (!plugin || typeof plugin.mount !== "function") {
    throw new Error(`Game plugin "${slug}" is missing a default mount() function`);
  }

  const themeClass = plugin.themeClass || `theme-${slug}`;
  containerEl.classList.add(themeClass);
  const handle = plugin.mount(containerEl, ctx) || {};

  return {
    slug,
    themeClass,
    update(viewState) {
      if (typeof handle.update === "function") {
        handle.update(viewState);
      }
    },
    event(evt) {
      if (typeof handle.event === "function") {
        handle.event(evt);
      }
    },
    unmount() {
      try {
        if (typeof handle.unmount === "function") {
          handle.unmount();
        }
      } finally {
        containerEl.classList.remove(themeClass);
        containerEl.removeAttribute("data-game");
        if (document.documentElement.getAttribute("data-game") === slug) {
          document.documentElement.removeAttribute("data-game");
        }
        clear(containerEl);
      }
    },
  };
}
