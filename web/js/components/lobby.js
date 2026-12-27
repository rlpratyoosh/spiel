import { avatarBadge, clear, el, setText } from "../dom.js";
import { mountGame } from "../game_host.js";
import { applySessionMeta } from "../meta.js";
import { SpielSocket } from "../ws.js";
import { renderConfigForm } from "./config_form.js";
import { createScoreboard } from "./scoreboard.js";

export function renderLobby(containerEl, { router, user, games = [], roomCode, sessionId, notify, audioCue }) {
  clear(containerEl);

  const isSolo = Boolean(sessionId);
  const currentUserId = user?.id || "";

  let snapshot = null;
  let prevStatus = null;
  let lastGameState = null;
  let lastMatchFinished = null;
  let mountedGame = null;
  let mountingSlug = null;
  let mountToken = 0;
  let disposed = false;
  let draftConfig = {};

  const scoreboard = createScoreboard({ currentUserId });

  const connDot = el("span", { class: "conn-status__dot", "aria-hidden": "true" });
  const connLabel = el("span", null, "Connecting");
  const connEl = el("span", { class: "conn-status" }, connDot, connLabel);

  const copyBtn = !isSolo && roomCode
    ? el("button", {
        class: "btn btn--ghost btn--sm",
        type: "button",
        onClick: async () => {
          try {
            await navigator.clipboard.writeText(window.location.href);
            if (notify) notify("Invite link copied", "success");
          } catch {
            if (notify) notify(`Room code: ${roomCode}`, "info");
          }
        },
      }, "Copy link")
    : null;

  const leaveBtn = el("button", {
    class: "btn btn--danger btn--sm",
    type: "button",
    onClick: () => {
      const sent = socket.send("lobby.leave", {});
      if (sent) {
        window.setTimeout(() => socket.close(), 50);
      } else {
        socket.close();
      }
      router.navigate("/");
    },
  }, isSolo ? "Back to hub" : "Leave room");

  const headerEl = el("section", { class: "room-header" },
    el("div", { class: "room-header__info" },
      isSolo
        ? el("span", { class: "badge badge--accent" }, "Solo session")
        : el("span", { class: "room-code" }, roomCode),
      connEl,
    ),
    el("div", { class: "room-header__actions" },
      !isSolo ? scoreboard.toggleBtn : null,
      copyBtn,
      leaveBtn,
    ),
  );

  const bodyEl = el("div");
  const shellEl = el("div", { class: "room-shell" }, headerEl, bodyEl);
  containerEl.appendChild(shellEl);

  const socket = new SpielSocket(
    isSolo ? { solo: sessionId } : { room: roomCode },
    {
      onStatus(status) {
        connEl.className = `conn-status conn-status--${status}`;
        if (status === "connected") setText(connLabel, "Connected");
        else if (status === "reconnecting") setText(connLabel, "Reconnecting...");
        else if (status === "disconnected") setText(connLabel, "Disconnected");
        else setText(connLabel, "Connecting...");
      },
      onSnapshot(nextSnap) {
        const nextStatus = nextSnap.status;
        snapshot = nextSnap;
        if (nextSnap.selected_game) {
          document.documentElement.setAttribute("data-game", nextSnap.selected_game);
        } else {
          document.documentElement.removeAttribute("data-game");
        }
        if (nextSnap.game_config && typeof nextSnap.game_config === "object") {
          draftConfig = { ...nextSnap.game_config };
        }
        if (nextStatus === "lobby") {
          lastGameState = null;
        } else if (prevStatus !== "playing" && nextStatus === "playing") {
          lastGameState = nextSnap.game_state || null;
        } else if (nextSnap.game_state) {
          lastGameState = nextSnap.game_state;
        }
        if (nextStatus !== "postmatch") {
          lastMatchFinished = null;
        }
        prevStatus = nextStatus;
        applySessionMeta({
          isSolo,
          roomCode,
          gameSlug: nextSnap.selected_game,
          games,
          playerCount: Array.isArray(nextSnap.players) ? nextSnap.players.length : 0,
          maxOccupancy: nextSnap.max_occupancy || 16,
          status: nextStatus,
        });
        scoreboard.update(nextSnap.players || [], nextSnap.session_scores || {});
        renderBody();
      },
      onGameState(viewState) {
        lastGameState = viewState;
        if (mountedGame) {
          mountedGame.update(viewState);
        }
      },
      onGameEvent(evt) {
        if (mountedGame) {
          mountedGame.event(evt);
        }
      },
      onMatchFinished(payload) {
        lastMatchFinished = payload;
        if (snapshot) {
          snapshot = {
            ...snapshot,
            status: "postmatch",
            session_scores: payload?.session_scores || snapshot.session_scores || {},
          };
          prevStatus = "postmatch";
          scoreboard.update(snapshot.players || [], snapshot.session_scores || {});
        }
        if (audioCue) audioCue("win");
        renderBody();
      },
      onError(errPayload) {
        if (notify) {
          notify(errPayload?.message || errPayload?.code || "Action rejected", "error");
        }
      },
      onForceClose(code) {
        if (notify) {
          notify(code === 4003 ? "You were removed from the room." : "Session ended.", "warning");
        }
        router.navigate(code === 4001 ? "/login" : "/", { replace: true });
      },
    },
  );

  function unmountActiveGame() {
    mountToken += 1;
    if (mountedGame) {
      try {
        mountedGame.unmount();
      } catch {
        // Ignore unmount errors.
      }
      mountedGame = null;
    }
    mountingSlug = null;
  }

  function findGameItem(slug) {
    if (!slug) return null;
    return games.find((g) => g.meta?.slug === slug) || null;
  }

  function renderLobbyView() {
    unmountActiveGame();

    const activeEl = document.activeElement;
    const focusedId = activeEl && bodyEl.contains(activeEl) && activeEl.id ? activeEl.id : null;
    const selStart = focusedId && typeof activeEl.selectionStart === "number" ? activeEl.selectionStart : null;
    const selEnd = focusedId && typeof activeEl.selectionEnd === "number" ? activeEl.selectionEnd : null;

    clear(bodyEl);

    const players = snapshot.players || [];
    const me = players.find((p) => p.user_id === currentUserId);
    const isHost = Boolean(snapshot.host_id === currentUserId || me?.is_host);
    const selectedItem = findGameItem(snapshot.selected_game);
    const selectedSlug = selectedItem?.meta?.slug || snapshot.selected_game || "";
    const minPlayers = selectedItem?.meta?.min_players || 1;
    const maxPlayers = selectedItem?.meta?.max_players || 16;
    const countOk = Boolean(selectedItem) && players.length >= minPlayers && players.length <= maxPlayers;
    const allReady = players.every((p) => p.is_host || p.status === "spectating" || p.status === "forfeited" || Boolean(p.ready));
    const canStart = countOk && allReady;

    const picker = el("div", { class: "game-picker" },
      games.map((item) => {
        const meta = item.meta || {};
        const selected = meta.slug === selectedSlug;
        return el("button", {
          class: `game-picker__item${selected ? " game-picker__item--selected" : ""}`,
          type: "button",
          dataset: { game: meta.slug },
          disabled: !isHost,
          onClick: () => {
            if (!isHost) return;
            if (audioCue) audioCue("click");
            socket.send("lobby.select_game", { game_slug: meta.slug, config: {} });
          },
        },
          el("span", { class: "game-picker__name" }, meta.name || meta.slug),
          el("span", { class: "game-picker__players tabular-nums" }, `${meta.min_players || 1}-${meta.max_players || 16} players`),
        );
      }),
    );

    const configForm = selectedItem
      ? renderConfigForm({
          schema: selectedItem?.config_schema || [],
          values: draftConfig,
          disabled: !isHost,
          onChange: (nextCfg) => {
            draftConfig = nextCfg;
            if (isHost && selectedSlug) {
              socket.send("lobby.select_game", { game_slug: selectedSlug, config: nextCfg });
            }
          },
        })
      : el("p", { class: "muted" }, isHost ? "Pick a game above to configure settings." : "Waiting for the host to pick a game.");

    const readyBtn = !isHost && me
      ? el("button", {
          class: `btn ${me.ready ? "" : "btn--primary"}`,
          type: "button",
          onClick: () => {
            socket.send("lobby.set_ready", { ready: !me.ready });
          },
        }, me.ready ? "Not ready" : "Ready up")
      : null;

    const startHint = isHost && selectedItem && !countOk
      ? el("span", { class: "muted" }, `Needs ${minPlayers}-${maxPlayers} players (currently ${players.length}).`)
      : isHost && selectedItem && !allReady
        ? el("span", { class: "muted" }, "Waiting for all players to ready up.")
        : null;

    const startBtn = isHost
      ? el("button", {
          class: "btn btn--primary",
          type: "button",
          disabled: !canStart,
          onClick: () => {
            if (audioCue) audioCue("start");
            socket.send("lobby.start", {});
          },
        }, "Start match")
      : null;

    const playerList = el("ul", { class: "player-list" },
      players.map((p) => {
        const isReconnecting = p.status === "reconnecting";
        const isSpectating = p.status === "spectating";
        const isForfeited = p.status === "forfeited";
        const rowCls = (isReconnecting || isForfeited) ? "player-row player-row--disconnected" : "player-row";
        const canKick = isHost && p.user_id !== currentUserId;
        const statusBadge = isReconnecting
          ? el("span", { class: "badge badge--warning" }, "Reconnecting")
          : isForfeited
            ? el("span", { class: "badge badge--warning" }, "Left")
            : isSpectating
              ? el("span", { class: "badge" }, "Spectating")
              : p.ready || p.is_host
                ? el("span", { class: "badge badge--success" }, "Ready")
                : el("span", { class: "badge" }, "Waiting");
        return el("li", { class: rowCls },
          el("div", { class: "player-row__identity" },
            avatarBadge(p.display_name || p.username, p.avatar_color, "avatar--sm"),
            el("span", { class: "player-row__name" }, p.display_name || p.username),
            p.is_host ? el("span", { class: "badge badge--accent" }, "Host") : null,
          ),
          el("div", { class: "player-row__meta" },
            statusBadge,
            canKick
              ? el("button", {
                  class: "btn btn--danger btn--sm",
                  type: "button",
                  onClick: () => socket.send("lobby.kick", { user_id: p.user_id }),
                }, "Kick")
              : null,
          ),
        );
      }),
    );

    const layout = el("div", { class: "lobby-layout" },
      el("div", { class: "lobby-main" },
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" }, "Choose a game"),
          picker,
        ),
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" }, "Match settings"),
          configForm,
        ),
        el("div", { class: "lobby-footer" }, startHint, startBtn, readyBtn),
      ),
      el("div", { class: "lobby-side" },
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" },
            el("span", null, "Players"),
            el("span", { class: "badge tabular-nums" }, `${players.length}`),
          ),
          playerList,
        ),
      ),
    );

    bodyEl.appendChild(layout);

    if (focusedId) {
      const nextFocused = document.getElementById(focusedId);
      if (nextFocused && typeof nextFocused.focus === "function") {
        nextFocused.focus();
        if (selStart != null && selEnd != null && typeof nextFocused.setSelectionRange === "function") {
          try {
            nextFocused.setSelectionRange(selStart, selEnd);
          } catch {
            // Ignore non-text inputs (e.g. number).
          }
        }
      }
    }
  }

  function renderPlayingView() {
    const slug = snapshot.selected_game;
    const existingStage = bodyEl.querySelector(".game-stage");
    if (existingStage && mountedGame && mountedGame.slug === slug) {
      if (lastGameState) {
        mountedGame.update(lastGameState);
      }
      return;
    }
    if (existingStage && mountingSlug === slug) {
      return;
    }

    unmountActiveGame();
    clear(bodyEl);

    const stageEl = el("section", { class: "game-stage", "aria-live": "polite" },
      el("div", { class: "loading-state" }, `Loading ${slug}...`),
    );

    const layout = isSolo
      ? stageEl
      : el("div", { class: "stage-layout" }, stageEl, scoreboard.panelEl);
    bodyEl.appendChild(layout);

    const me = (snapshot.players || []).find((p) => p.user_id === currentUserId);
    const isSpectator = Boolean(me && (me.status === "spectating" || me.status === "forfeited"));
    mountingSlug = slug;
    const token = ++mountToken;
    const ctx = {
      sendAction(type, payload = {}) {
        socket.send("game.action", { type, payload });
      },
      currentUser: user,
      isSpectator,
      roomMeta: snapshot,
      audioCue,
      serverNowMs: () => socket.serverNowMs(),
    };

    mountGame(stageEl, slug, ctx)
      .then((handle) => {
        if (disposed || token !== mountToken || mountingSlug !== slug) {
          handle.unmount();
          return;
        }
        mountedGame = handle;
        if (lastGameState) {
          mountedGame.update(lastGameState);
        }
      })
      .catch((err) => {
        if (disposed || token !== mountToken || mountingSlug !== slug) return;
        clear(stageEl);
        stageEl.appendChild(el("div", { class: "error-banner" }, err?.message || "Failed to load game plugin."));
      });
  }

  function renderFinishedView() {
    unmountActiveGame();
    clear(bodyEl);

    const players = snapshot.players || [];
    const byId = new Map(players.map((p) => [p.user_id, p]));
    const isHost = Boolean(snapshot.host_id === currentUserId);
    const isDaily = snapshot.mode === "daily";
    const canPlayAgain = isDaily ? false : (isSolo || isHost);
    const deltas = lastMatchFinished?.session_scores_delta || {};
    const apiPlayers = Array.isArray(lastMatchFinished?.result?.players)
      ? lastMatchFinished.result.players
      : Array.isArray(lastMatchFinished?.players)
        ? lastMatchFinished.players
        : null;
    const resultRows = apiPlayers
      ? apiPlayers
      : Object.entries(snapshot.session_scores || {}).map(([id, score]) => ({
          user_id: id,
          score,
          rank: 0,
        }));

    const rowsSorted = [...resultRows].sort((a, b) => {
      const ra = Number(a.rank || 0);
      const rb = Number(b.rank || 0);
      if (ra > 0 && rb > 0 && ra !== rb) return ra - rb;
      return (b.score || 0) - (a.score || 0);
    });

    const showDeltas = !isSolo && Object.keys(deltas).length > 0;
    const streakVal = lastMatchFinished?.updated_personal_streak;

    const table = el("div", { class: "table-wrap" },
      el("table", { class: "data-table" },
        el("thead", null,
          el("tr", null,
            el("th", null, "Rank"),
            el("th", null, "Player"),
            el("th", null, "Score"),
            showDeltas ? el("th", null, "Session +/-") : null,
          ),
        ),
        el("tbody", null,
          rowsSorted.map((row, idx) => {
            const p = byId.get(row.user_id) || {};
            const isSelf = row.user_id === currentUserId;
            const delta = Number(deltas[row.user_id] ?? 0);
            return el("tr", { class: isSelf ? "data-table__row--self" : "" },
              el("td", { class: "tabular-nums" }, String(row.rank || idx + 1)),
              el("td", null,
                el("span", { class: "data-table__player" },
                  avatarBadge(p.display_name || p.username || "?", p.avatar_color, "avatar--sm"),
                  el("span", null, p.display_name || p.username || row.user_id),
                  row.won ? el("span", { class: "badge badge--success" }, "Winner") : null,
                ),
              ),
              el("td", { class: "tabular-nums" }, String(row.score ?? 0)),
              showDeltas
                ? el("td", { class: "tabular-nums" }, delta > 0 ? `+${delta}` : String(delta))
                : null,
            );
          }),
        ),
      ),
    );

    const streakNote = typeof streakVal === "number" && streakVal > 0
      ? el("p", { class: "badge badge--accent" }, `Streak: ${streakVal}`)
      : null;

    const playAgainBtn = canPlayAgain
      ? el("button", {
          class: "btn btn--primary",
          type: "button",
          onClick: () => {
            if (audioCue) audioCue("start");
            socket.send("lobby.start", {});
          },
        }, "Play again")
      : null;

    const returnBtn = !isSolo && isHost
      ? el("button", {
          class: "btn",
          type: "button",
          onClick: () => socket.send("lobby.return_to_lobby", {}),
        }, "Return to lobby")
      : null;

    const hubBtn = el("button", {
      class: "btn",
      type: "button",
      onClick: () => router.navigate("/"),
    }, "Back to games");

    const card = el("section", { class: "card finished-card" },
      el("h2", { class: "finished-card__title" }, "Match complete"),
      streakNote,
      table,
      el("div", { class: "finished-card__actions" }, playAgainBtn, returnBtn, hubBtn),
    );

    bodyEl.appendChild(card);
  }

  function renderBody() {
    if (!snapshot) {
      clear(bodyEl);
      bodyEl.appendChild(el("div", { class: "loading-state" }, "Connecting to match..."));
      return;
    }
    if (snapshot.status === "lobby") {
      renderLobbyView();
    } else if (snapshot.status === "playing") {
      renderPlayingView();
    } else if (snapshot.status === "postmatch") {
      renderFinishedView();
    } else {
      renderLobbyView();
    }
  }

  renderBody();
  socket.connect();

  return () => {
    disposed = true;
    scoreboard.destroy();
    unmountActiveGame();
    socket.close();
    document.documentElement.removeAttribute("data-game");
    clear(containerEl);
  };
}
