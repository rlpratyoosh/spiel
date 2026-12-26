function makeEl(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = String(text);
  return node;
}

function clearNode(node) {
  while (node.firstChild) {
    node.removeChild(node.firstChild);
  }
}

function formatNumber(val) {
  if (typeof val !== "number" || !Number.isFinite(val)) return "?";
  if (Number.isInteger(val)) return val.toLocaleString();
  return val.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

export default {
  slug: "higherlower",
  themeClass: "theme-higherlower",
  mount(containerEl, ctx) {
    clearNode(containerEl);

    let view = null;
    let timerId = null;

    const currentUserId = (ctx.currentUser && ctx.currentUser.id) || "";

    const root = makeEl("div", "hl-root");

    const header = makeEl("div", "hl-header");
    const titleGroup = makeEl("div", "hl-title-group");
    titleGroup.appendChild(makeEl("h2", "hl-title", "Higher / Lower"));
    const roundBadge = makeEl("span", "badge tabular-nums", "Round 1");
    const variantBadge = makeEl("span", "badge", "streak");
    titleGroup.appendChild(roundBadge);
    titleGroup.appendChild(variantBadge);
    const timerEl = makeEl("div", "hl-timer", "--s");
    header.appendChild(titleGroup);
    header.appendChild(timerEl);

    const progressEl = makeEl("progress", "hl-progress");
    progressEl.max = 100;
    progressEl.value = 100;

    const deckMeta = makeEl("div", "hl-deck-meta");
    const deckTitleEl = makeEl("div", "hl-deck-title", "");
    const metricLabelEl = makeEl("div", "hl-metric-label", "");
    deckMeta.appendChild(deckTitleEl);
    deckMeta.appendChild(metricLabelEl);

    const arena = makeEl("div", "hl-arena");

    const cardA = makeEl("article", "hl-card");
    const nameA = makeEl("h3", "hl-card__name", "");
    const subA = makeEl("p", "hl-card__sub", "");
    const valA = makeEl("div", "hl-card__value", "--");
    const unitA = makeEl("div", "hl-card__unit", "");
    cardA.appendChild(nameA);
    cardA.appendChild(subA);
    cardA.appendChild(valA);
    cardA.appendChild(unitA);

    const vsEl = makeEl("div", "hl-vs", "VS");
    vsEl.setAttribute("aria-hidden", "true");

    const cardB = makeEl("article", "hl-card hl-card--b");
    const nameB = makeEl("h3", "hl-card__name", "");
    const subB = makeEl("p", "hl-card__sub", "");
    const valB = makeEl("div", "hl-card__value", "?");
    const unitB = makeEl("div", "hl-card__unit", "");
    cardB.appendChild(nameB);
    cardB.appendChild(subB);
    cardB.appendChild(valB);
    cardB.appendChild(unitB);

    arena.appendChild(cardA);
    arena.appendChild(vsEl);
    arena.appendChild(cardB);

    const controls = makeEl("div", "hl-controls");
    const higherBtn = makeEl("button", "hl-btn hl-btn--higher", "Higher");
    higherBtn.type = "button";
    const lowerBtn = makeEl("button", "hl-btn hl-btn--lower", "Lower");
    lowerBtn.type = "button";
    const nextBtn = makeEl("button", "hl-btn hl-btn--next", "Next pair");
    nextBtn.type = "button";
    nextBtn.hidden = true;

    higherBtn.addEventListener("click", () => sendPick("higher"));
    lowerBtn.addEventListener("click", () => sendPick("lower"));
    nextBtn.addEventListener("click", () => {
      ctx.sendAction("next_round", {});
      if (ctx.audioCue) ctx.audioCue("click");
    });

    controls.appendChild(higherBtn);
    controls.appendChild(lowerBtn);
    controls.appendChild(nextBtn);

    const statusEl = makeEl("div", "hl-status", "");
    statusEl.setAttribute("role", "status");
    statusEl.setAttribute("aria-live", "polite");

    const playersList = makeEl("div", "hl-players");

    root.appendChild(header);
    root.appendChild(progressEl);
    root.appendChild(deckMeta);
    root.appendChild(arena);
    root.appendChild(controls);
    root.appendChild(statusEl);
    root.appendChild(playersList);
    containerEl.appendChild(root);

    function canPick() {
      if (!view || view.phase !== "playing" || view.finished) return false;
      const players = Array.isArray(view.players) ? view.players : [];
      const self = players.find((p) => p.user_id === currentUserId);
      if (!self || self.eliminated || self.forfeited) return false;
      return !(self.round_pick && self.round_pick.locked);
    }

    function sendPick(choice) {
      if (!canPick()) return;
      ctx.sendAction("pick", { choice });
      if (ctx.audioCue) ctx.audioCue("click");
    }

    function onKeyDown(evt) {
      if (evt.ctrlKey || evt.metaKey || evt.altKey) return;
      const tag = evt.target && evt.target.tagName ? evt.target.tagName.toLowerCase() : "";
      if (tag === "input" || tag === "textarea" || tag === "select") return;
      if (canPick()) {
        if (evt.key === "ArrowUp" || evt.key === "h" || evt.key === "H") {
          evt.preventDefault();
          sendPick("higher");
        } else if (evt.key === "ArrowDown" || evt.key === "l" || evt.key === "L") {
          evt.preventDefault();
          sendPick("lower");
        }
      } else if (evt.key === "Enter" && !nextBtn.hidden) {
        evt.preventDefault();
        ctx.sendAction("next_round", {});
      }
    }

    window.addEventListener("keydown", onKeyDown);

    function renderTimer() {
      if (!view || !view.phase_ends_at || view.finished || view.mode === "solo") {
        timerEl.textContent = view && view.finished ? "Done" : view && view.mode === "solo" ? "Solo" : "--s";
        progressEl.value = view && view.mode === "solo" ? 100 : 0;
        return;
      }
      const nowMs = ctx.serverNowMs ? ctx.serverNowMs() : Date.now();
      const endMs = Date.parse(view.phase_ends_at);
      if (Number.isNaN(endMs)) return;
      const remMs = Math.max(0, endMs - nowMs);
      const totalMs = Math.max(1000, view.round_ms || 10000);
      timerEl.textContent = `${(remMs / 1000).toFixed(1)}s`;
      progressEl.max = 100;
      progressEl.value = Math.min(100, Math.max(0, Math.round((remMs / totalMs) * 100)));
    }

    function render() {
      if (!view) return;
      const totalRounds = view.total_rounds || 0;
      roundBadge.textContent = totalRounds > 0
        ? `Round ${view.round_number || 1} / ${totalRounds}`
        : `Round ${view.round_number || 1}`;
      variantBadge.textContent = view.mode === "solo" ? "Solo Endless" : (view.variant || "showdown");

      const pair = view.pair || {};
      deckTitleEl.textContent = pair.deck_title || "";
      metricLabelEl.textContent = pair.metric_label || "";

      const itemA = pair.item_a || {};
      const itemB = pair.item_b || {};
      nameA.textContent = itemA.name || "";
      subA.textContent = itemA.subtitle || "";
      valA.textContent = formatNumber(itemA.value);
      unitA.textContent = pair.unit || "";

      const isRevealed = view.phase === "reveal" || view.phase === "finished" || view.finished;
      nameB.textContent = itemB.name || "";
      subB.textContent = itemB.subtitle || "";
      valB.textContent = isRevealed && typeof itemB.value === "number" ? formatNumber(itemB.value) : "?";
      unitB.textContent = isRevealed ? (pair.unit || "") : "Higher or lower?";

      const players = Array.isArray(view.players) ? view.players : [];
      const self = players.find((p) => p.user_id === currentUserId) || null;
      const selfPick = self && self.round_pick ? self.round_pick : null;

      if (isRevealed && selfPick && typeof selfPick.correct === "boolean") {
        cardB.className = selfPick.correct
          ? "hl-card hl-card--b hl-card--correct"
          : "hl-card hl-card--b hl-card--wrong";
        statusEl.textContent = selfPick.correct
          ? `Correct! +${selfPick.points || 0} pts${selfPick.speed_bonus ? ` (${selfPick.speed_bonus} speed)` : ""}`
          : selfPick.timed_out
            ? "Time ran out!"
            : "Wrong call!";
      } else if (view.phase === "playing" && selfPick && selfPick.locked) {
        cardB.className = "hl-card hl-card--b";
        statusEl.textContent = `Locked in: ${selfPick.choice || ""}`;
      } else if (view.finished) {
        cardB.className = "hl-card hl-card--b";
        statusEl.textContent = "Match complete.";
      } else {
        cardB.className = "hl-card hl-card--b";
        statusEl.textContent = "";
      }

      const pickEnabled = canPick();
      higherBtn.disabled = !pickEnabled;
      lowerBtn.disabled = !pickEnabled;
      const showNext = view.phase === "reveal" && !view.finished && view.mode === "solo";
      higherBtn.hidden = showNext;
      lowerBtn.hidden = showNext;
      nextBtn.hidden = !showNext;

      clearNode(playersList);
      const sorted = [...players].sort((a, b) => {
        if (view.variant === "elimination" && view.mode !== "solo") {
          if ((b.rounds_survived || 0) !== (a.rounds_survived || 0)) {
            return (b.rounds_survived || 0) - (a.rounds_survived || 0);
          }
          if ((b.cumulative_speed_bonus || 0) !== (a.cumulative_speed_bonus || 0)) {
            return (b.cumulative_speed_bonus || 0) - (a.cumulative_speed_bonus || 0);
          }
        }
        return (b.total_score || 0) - (a.total_score || 0);
      });
      for (const p of sorted) {
        const isSelf = p.user_id === currentUserId;
        const row = makeEl("div", isSelf ? "hl-player hl-player--self" : "hl-player");

        const left = makeEl("div", "hl-player__left");
        left.appendChild(makeEl("span", "hl-player__name", p.display_name || "Player"));
        if (p.eliminated) {
          left.appendChild(makeEl("span", "badge badge--danger", "Out"));
        } else if (p.forfeited) {
          left.appendChild(makeEl("span", "badge badge--warning", "Left"));
        } else if (p.current_chain > 0) {
          left.appendChild(makeEl("span", "badge badge--accent tabular-nums", `${p.current_chain}x`));
        }

        const right = makeEl("div", "hl-player__right");
        if (p.round_pick) {
          if (isRevealed && typeof p.round_pick.correct === "boolean") {
            const label = p.round_pick.correct ? "Correct" : p.round_pick.timed_out ? "Timeout" : "Wrong";
            const cls = p.round_pick.correct ? "badge badge--success" : "badge badge--danger";
            right.appendChild(makeEl("span", cls, label));
          } else if (p.round_pick.locked) {
            right.appendChild(makeEl("span", "badge badge--accent", "Locked"));
          }
        }
        right.appendChild(makeEl("span", "hl-score", `${p.total_score || 0} pts`));

        row.appendChild(left);
        row.appendChild(right);
        playersList.appendChild(row);
      }

      renderTimer();
    }

    timerId = window.setInterval(renderTimer, 150);

    return {
      update(nextView) {
        view = nextView;
        render();
      },
      event(evt) {
        if (!evt || !evt.type) return;
        if (evt.type === "round_reveal") {
          if (ctx.audioCue && view && Array.isArray(view.players)) {
            const self = view.players.find((p) => p.user_id === currentUserId);
            const ok = Boolean(self && self.round_pick && self.round_pick.correct);
            ctx.audioCue(ok ? "correct" : "error");
          }
        }
      },
      unmount() {
        window.removeEventListener("keydown", onKeyDown);
        if (timerId != null) {
          window.clearInterval(timerId);
          timerId = null;
        }
      },
    };
  },
};
