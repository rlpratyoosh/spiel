const DEFAULT_TITLE = "spiel - Private Browser Games";
const DEFAULT_DESCRIPTION = "Host a private game room with friends or launch a solo or daily run across Wordle, Word Bomb, Krillion, and Higher / Lower.";
const DEFAULT_IMAGE = "/og/default.png";
const DEFAULT_THEME_COLOR = "#050a14";

const GAME_THEME_COLORS = {
  wordle: "#04120c",
  wordbomb: "#180804",
  krillion: "#031018",
  higherlower: "#10081c",
};

const GAME_OG_IMAGES = {
  wordle: "/og/wordle.png",
  wordbomb: "/og/wordbomb.png",
  krillion: "/og/krillion.png",
  higherlower: "/og/higherlower.png",
};

function upsertMeta(attrName, attrValue, content) {
  const selector = `meta[${attrName}="${attrValue}"]`;
  let tag = document.head.querySelector(selector);
  if (!tag) {
    tag = document.createElement("meta");
    tag.setAttribute(attrName, attrValue);
    document.head.appendChild(tag);
  }
  tag.setAttribute("content", content);
}

function upsertCanonical(href) {
  let link = document.head.querySelector('link[rel="canonical"]');
  if (!link) {
    link = document.createElement("link");
    link.setAttribute("rel", "canonical");
    document.head.appendChild(link);
  }
  link.setAttribute("href", href);
}

function absoluteURL(relPath) {
  try {
    return new URL(relPath, window.location.origin).href;
  } catch {
    return relPath;
  }
}

export function applyMeta({
  title = DEFAULT_TITLE,
  description = DEFAULT_DESCRIPTION,
  image = DEFAULT_IMAGE,
  imageAlt = title,
  themeColor = DEFAULT_THEME_COLOR,
  path = window.location.pathname,
} = {}) {
  document.title = title;
  const canonical = absoluteURL(path || "/");
  const absImage = absoluteURL(image || DEFAULT_IMAGE);

  upsertMeta("name", "description", description);
  upsertMeta("name", "theme-color", themeColor);
  upsertCanonical(canonical);

  upsertMeta("property", "og:title", title);
  upsertMeta("property", "og:description", description);
  upsertMeta("property", "og:url", canonical);
  upsertMeta("property", "og:image", absImage);
  upsertMeta("property", "og:image:alt", imageAlt);

  upsertMeta("name", "twitter:title", title);
  upsertMeta("name", "twitter:description", description);
  upsertMeta("name", "twitter:image", absImage);
  upsertMeta("name", "twitter:image:alt", imageAlt);
}

export function findGameMeta(games, slug) {
  if (!slug || !Array.isArray(games)) return null;
  const target = String(slug).toLowerCase();
  const entry = games.find((g) => String(g?.meta?.slug || "").toLowerCase() === target);
  return entry?.meta || null;
}

export function applyRouteMeta(route, games = []) {
  const name = route?.name || "hub";
  if (name === "login") {
    applyMeta({
      title: "Sign in | spiel",
      description: "Sign in to spiel for private browser game nights and daily challenges with friends.",
      path: "/login",
    });
    return;
  }
  if (name === "stats") {
    applyMeta({
      title: "Stats | spiel",
      description: "Track your match history, wins, streaks, and scores across every spiel game.",
      path: "/stats",
    });
    return;
  }
  if (name === "leaderboard") {
    const slug = String(route?.params?.slug || "").toLowerCase();
    const gm = findGameMeta(games, slug);
    if (gm) {
      applyMeta({
        title: `${gm.name} Leaderboard | spiel`,
        description: `See top players and high scores for ${gm.name} on spiel. ${gm.tagline || ""}`.trim(),
        image: GAME_OG_IMAGES[slug] || DEFAULT_IMAGE,
        themeColor: GAME_THEME_COLORS[slug] || DEFAULT_THEME_COLOR,
        path: `/leaderboard/${encodeURIComponent(slug)}`,
      });
    } else {
      applyMeta({
        title: "Leaderboard | spiel",
        description: "Explore top players and high scores across spiel games.",
        path: route?.path || "/leaderboard",
      });
    }
    return;
  }
  if (name === "room") {
    const code = String(route?.params?.code || "").toUpperCase();
    applyMeta({
      title: code ? `Join Room ${code} | spiel` : "Join Room | spiel",
      description: code
        ? `Join private game room ${code} on spiel. Host a game night with friends across Wordle, Word Bomb, Krillion, and Higher / Lower.`
        : "Join a private game room on spiel and play with friends.",
      path: code ? `/room/${encodeURIComponent(code)}` : "/room",
    });
    return;
  }
  if (name === "solo") {
    applyMeta({
      title: "Solo Match | spiel",
      description: "Play a solo or daily challenge on spiel across Wordle, Word Bomb, Krillion, and Higher / Lower.",
      path: route?.path || "/solo",
    });
    return;
  }
  applyMeta({ path: "/" });
}

export function applySessionMeta({ isSolo, roomCode, gameSlug, games = [], playerCount = 0, maxOccupancy = 0, status = "" }) {
  const slug = String(gameSlug || "").toLowerCase();
  const gm = findGameMeta(games, slug);
  if (isSolo) {
    if (gm) {
      applyMeta({
        title: `${gm.name} Solo | spiel`,
        description: `Play ${gm.name} solo or daily on spiel. ${gm.tagline || ""}`.trim(),
        image: GAME_OG_IMAGES[slug] || DEFAULT_IMAGE,
        themeColor: GAME_THEME_COLORS[slug] || DEFAULT_THEME_COLOR,
        path: window.location.pathname,
      });
    }
    return;
  }

  const code = String(roomCode || "").toUpperCase();
  const statusLabel = status === "lobby"
    ? "Lobby"
    : status === "playing"
      ? "In progress"
      : status === "postmatch"
        ? "Post-match"
        : "";
  const counts = maxOccupancy > 0
    ? `${playerCount}/${maxOccupancy} ${playerCount === 1 ? "player" : "players"}`
    : "";
  const details = [statusLabel, counts].filter(Boolean).join(", ");

  if (gm) {
    applyMeta({
      title: `Join ${gm.name} Room ${code} | spiel`,
      description: `Join private ${gm.name} room ${code} on spiel${details ? ` (${details})` : ""}. ${gm.tagline || ""}`.trim(),
      image: GAME_OG_IMAGES[slug] || DEFAULT_IMAGE,
      imageAlt: `${gm.name} on spiel - Room ${code}`,
      themeColor: GAME_THEME_COLORS[slug] || DEFAULT_THEME_COLOR,
      path: `/room/${encodeURIComponent(code)}`,
    });
  } else {
    applyMeta({
      title: `Join Room ${code} | spiel`,
      description: `Join private game room ${code} on spiel${details ? ` (${details})` : ""}. Pick a game and play with friends.`,
      path: `/room/${encodeURIComponent(code)}`,
    });
  }
}
