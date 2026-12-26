let unauthorizedHandler = null;

export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = typeof fn === "function" ? fn : null;
}

export class ApiError extends Error {
  constructor(status, code, message, retryAfter = 0) {
    super(message || code || `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.code = code || "ERROR";
    this.retryAfter = retryAfter;
  }
}

export async function request(method, path, body = undefined) {
  const headers = {
    "X-Requested-With": "spiel",
  };
  const init = {
    method,
    headers,
    credentials: "same-origin",
  };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }

  const res = await fetch(path, init);
  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }

  if (!res.ok) {
    const code = data?.error?.code || data?.code || "HTTP_ERROR";
    const msg = data?.error?.message || data?.message || `Request failed (${res.status})`;
    const retryAfter = Number(res.headers.get("Retry-After") || data?.error?.retry_after || 0);
    if (res.status === 401 && unauthorizedHandler && !path.startsWith("/api/auth/login") && !path.startsWith("/api/auth/me")) {
      unauthorizedHandler();
    }
    throw new ApiError(res.status, code, msg, retryAfter);
  }

  return data;
}

export function login(username, password) {
  return request("POST", "/api/auth/login", { username, password });
}

export function logout() {
  return request("POST", "/api/auth/logout");
}

export function me() {
  return request("GET", "/api/auth/me");
}

export function listGames() {
  return request("GET", "/api/games");
}

export function getMyStats(limit = 20) {
  return request("GET", `/api/stats/me?limit=${encodeURIComponent(String(limit))}`);
}

export function getLeaderboard(slug) {
  return request("GET", `/api/leaderboard/${encodeURIComponent(slug)}`);
}

export function createRoom() {
  return request("POST", "/api/rooms");
}

export function getRoomPreview(code) {
  return request("GET", `/api/rooms/${encodeURIComponent(code.toUpperCase())}`);
}

export function startSolo(slug, mode = "solo", config = {}) {
  return request("POST", `/api/solo/${encodeURIComponent(slug)}`, { mode, config });
}
