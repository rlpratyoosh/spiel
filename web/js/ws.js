const MAX_BACKOFF_MS = 10000;
const BASE_BACKOFF_MS = 500;
const PING_INTERVAL_MS = 20000;
const MAX_RECONNECT_ATTEMPTS = 8;

export class SpielSocket {
  constructor(target, handlers = {}) {
    this.target = target;
    this.handlers = handlers;
    this.ws = null;
    this.closedByClient = false;
    this.reconnectAttempts = 0;
    this.reconnectTimer = null;
    this.pingTimer = null;
    this.lastSeq = 0;
    this.clockOffsetMs = 0;
  }

  connect() {
    this.closedByClient = false;
    this._clearTimers();
    this._emitStatus(this.reconnectAttempts > 0 ? "reconnecting" : "connecting");

    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const query = this.target.room
      ? `room=${encodeURIComponent(this.target.room)}`
      : `solo=${encodeURIComponent(this.target.solo)}`;
    const url = `${proto}//${window.location.host}/ws?${query}`;

    const ws = new WebSocket(url);
    this.ws = ws;

    ws.addEventListener("open", () => {
      this.reconnectAttempts = 0;
      this._emitStatus("connected");
      this.sendPing();
      this.pingTimer = window.setInterval(() => this.sendPing(), PING_INTERVAL_MS);
    });

    ws.addEventListener("message", (event) => {
      let msg;
      try {
        msg = JSON.parse(event.data);
      } catch {
        return;
      }
      this._handleMessage(msg);
    });

    ws.addEventListener("close", (event) => {
      this._clearPing();
      if (this.closedByClient) {
        this._emitStatus("disconnected");
        return;
      }
      if (event.code === 4001 || event.code === 4003) {
        this._emitStatus("disconnected");
        if (this.handlers.onForceClose) {
          this.handlers.onForceClose(event.code, event.reason || "");
        }
        return;
      }
      this._scheduleReconnect();
    });

    ws.addEventListener("error", () => {
      // Close event handles reconnect scheduling.
    });
  }

  _handleMessage(msg) {
    if (!msg || !msg.type) return;
    const payload = msg.payload;

    if (msg.type === "pong" && payload) {
      const now = Date.now();
      const serverNow = Number(payload.server_now_ms || 0);
      const clientTS = Number(payload.client_ts || 0);
      if (serverNow > 0 && clientTS > 0) {
        const rtt = Math.max(0, now - clientTS);
        this.clockOffsetMs = serverNow - (clientTS + rtt / 2);
      }
      return;
    }

    if (msg.type === "room.snapshot" && payload) {
      const seq = Number(payload.seq || msg.seq || 0);
      if (seq > 0) {
        if (seq < this.lastSeq) return;
        this.lastSeq = seq;
      }
      if (payload.server_now_ms || msg.server_now_ms) {
        this.clockOffsetMs = Number(payload.server_now_ms || msg.server_now_ms) - Date.now();
      }
      if (this.handlers.onSnapshot) this.handlers.onSnapshot(payload);
      return;
    }

    if (msg.type === "game.state" && payload) {
      const seq = Number(msg.seq || 0);
      if (seq > 0) {
        if (seq < this.lastSeq) return;
        this.lastSeq = seq;
      }
      if (msg.server_now_ms) {
        this.clockOffsetMs = Number(msg.server_now_ms) - Date.now();
      }
      if (this.handlers.onGameState) this.handlers.onGameState(payload);
      return;
    }

    if (msg.type === "game.event" && payload) {
      if (this.handlers.onGameEvent) this.handlers.onGameEvent(payload);
      return;
    }

    if (msg.type === "match.finished" && payload) {
      if (this.handlers.onMatchFinished) this.handlers.onMatchFinished(payload);
      return;
    }

    if (msg.type === "error" && payload) {
      if (this.handlers.onError) this.handlers.onError(payload);
    }
  }

  _scheduleReconnect() {
    if (this.reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
      this._emitStatus("disconnected");
      if (this.handlers.onError) {
        this.handlers.onError({ code: "connection_failed", message: "Unable to connect to session." });
      }
      if (this.handlers.onForceClose) {
        this.handlers.onForceClose(1006, "connection_failed");
      }
      return;
    }
    this._emitStatus("reconnecting");
    const exp = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * (2 ** this.reconnectAttempts));
    const jitter = Math.floor(Math.random() * 250);
    this.reconnectAttempts += 1;
    this.reconnectTimer = window.setTimeout(() => {
      if (!this.closedByClient) {
        this.connect();
      }
    }, exp + jitter);
  }

  _emitStatus(status) {
    if (this.handlers.onStatus) {
      this.handlers.onStatus(status);
    }
  }

  _clearPing() {
    if (this.pingTimer != null) {
      window.clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }

  _clearTimers() {
    this._clearPing();
    if (this.reconnectTimer != null) {
      window.clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  send(type, payload = undefined) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return false;
    }
    const envelope = payload === undefined ? { type } : { type, payload };
    try {
      this.ws.send(JSON.stringify(envelope));
      return true;
    } catch {
      return false;
    }
  }

  sendPing() {
    this.send("ping", { client_ts: Date.now() });
  }

  serverNowMs() {
    return Date.now() + this.clockOffsetMs;
  }

  close() {
    this.closedByClient = true;
    this._clearTimers();
    if (this.ws) {
      try {
        this.ws.close(1000, "client_close");
      } catch {
        // Ignore already-closed sockets.
      }
      this.ws = null;
    }
  }
}
