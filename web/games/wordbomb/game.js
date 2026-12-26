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

export default {
  slug: "wordbomb",
  themeClass: "theme-wordbomb",
  mount(containerEl, ctx) {
    clearNode(containerEl);

    let view = null;
    let timerId = null;
    let typingTimerId = null;
    let boomTimerId = null;
    let lastDraftSent = "";
    let liveDraftOverride = null;

    const currentUserId = (ctx.currentUser && ctx.currentUser.id) || "";

    const root = makeEl("div", "wb-root");

    const header = makeEl("div", "wb-header");
    const titleGroup = makeEl("div", "wb-title-group");
    titleGroup.appendChild(makeEl("h2", "wb-title", "Word Bomb"));
    const usedBadge = makeEl("span", "badge tabular-nums", "0 used");
    const diffBadge = makeEl("span", "badge", "normal");
    titleGroup.appendChild(usedBadge);
    titleGroup.appendChild(diffBadge);
    header.appendChild(titleGroup);

    const arena = makeEl("div", "wb-arena");
    const turnLabel = makeEl("div", "wb-turn-label", "Waiting for turn");
    const bombEl = makeEl("div", "wb-fragment-bomb", "...");

    const fuseWrap = makeEl("div", "wb-fuse-wrap");
    const fuseProgress = makeEl("progress", "wb-fuse-progress");
    fuseProgress.max = 100;
    fuseProgress.value = 100;
    const fuseText = makeEl("div", "wb-fuse-text", "--s");
    fuseWrap.appendChild(fuseProgress);
    fuseWrap.appendChild(fuseText);

    const liveDraftEl = makeEl("div", "wb-live-draft", "");

    const form = makeEl("form", "wb-form");
    const input = makeEl("input", "wb-input");
    input.type = "text";
    input.autocomplete = "off";
    input.maxLength = 64;
    input.placeholder = "Type a word with the fragment...";
    const submitBtn = makeEl("button", "wb-submit", "Send");
    submitBtn.type = "submit";
    form.appendChild(input);
    form.appendChild(submitBtn);

    const feedbackEl = makeEl("div", "wb-feedback", "");
    feedbackEl.setAttribute("role", "status");
    feedbackEl.setAttribute("aria-live", "polite");

    arena.appendChild(turnLabel);
    arena.appendChild(bombEl);
    arena.appendChild(fuseWrap);
    arena.appendChild(liveDraftEl);
    arena.appendChild(form);
    arena.appendChild(feedbackEl);

    const playersGrid = makeEl("div", "wb-players");

    root.appendChild(header);
    root.appendChild(arena);
    root.appendChild(playersGrid);
    containerEl.appendChild(root);

    function setFeedback(text, tone = "") {
      feedbackEl.textContent = text;
      feedbackEl.className = tone ? `wb-feedback wb-feedback--${tone}` : "wb-feedback";
    }

    function isMyTurn() {
      return Boolean(view && !view.finished && view.active_player_id === currentUserId);
    }

    function scheduleTypingSend() {
      if (!isMyTurn()) return;
      if (typingTimerId != null) return;
      typingTimerId = window.setTimeout(() => {
        typingTimerId = null;
        if (!isMyTurn()) return;
        const draft = input.value.slice(0, 64);
        if (draft !== lastDraftSent) {
          lastDraftSent = draft;
          ctx.sendAction("typing", { draft });
        }
      }, 90);
    }

    input.addEventListener("input", () => {
      if (isMyTurn()) {
        liveDraftEl.textContent = input.value.toUpperCase();
        scheduleTypingSend();
      }
    });

    form.addEventListener("submit", (evt) => {
      evt.preventDefault();
      if (!isMyTurn()) return;
      const word = input.value.trim();
      if (!word) return;
      ctx.sendAction("submit_word", { word });
      if (ctx.audioCue) ctx.audioCue("click");
    });

    function renderFuse() {
      if (!view || !view.turn_ends_at || view.finished) {
        fuseText.textContent = view && view.finished ? "Match complete" : "--s";
        fuseProgress.value = 0;
        bombEl.className = "wb-fragment-bomb";
        fuseProgress.className = "wb-fuse-progress";
        return;
      }
      const nowMs = ctx.serverNowMs ? ctx.serverNowMs() : Date.now();
      const endMs = Date.parse(view.turn_ends_at);
      if (Number.isNaN(endMs)) return;
      const remMs = Math.max(0, endMs - nowMs);
      const totalMs = Math.max(1000, view.fuse_ms || view.initial_fuse_ms || 12000);
      const urgent = remMs <= 3000;
      fuseProgress.max = 100;
      fuseProgress.value = Math.min(100, Math.max(0, Math.round((remMs / totalMs) * 100)));
      fuseText.textContent = `${(remMs / 1000).toFixed(1)}s`;
      bombEl.className = urgent ? "wb-fragment-bomb wb-fragment-bomb--urgent" : "wb-fragment-bomb";
      fuseProgress.className = urgent ? "wb-fuse-progress wb-fuse-progress--urgent" : "wb-fuse-progress";
    }

    function render() {
      if (!view) return;
      usedBadge.textContent = `${view.used_count || 0} used`;
      diffBadge.textContent = view.difficulty || "normal";
      bombEl.textContent = (view.fragment || "...").toUpperCase();

      const players = Array.isArray(view.players) ? view.players : [];
      const activePlayer = players.find((p) => p.user_id === view.active_player_id) || null;
      const myTurn = isMyTurn();

      if (view.finished) {
        turnLabel.textContent = "Match over";
      } else if (myTurn) {
        turnLabel.textContent = "Your turn!";
      } else if (activePlayer) {
        turnLabel.textContent = `${activePlayer.display_name || "Player"}'s turn`;
      } else {
        turnLabel.textContent = "Waiting";
      }

      input.disabled = !myTurn;
      submitBtn.disabled = !myTurn;
      if (myTurn && document.activeElement !== input) {
        input.focus();
      }

      const shownDraft = liveDraftOverride != null
        ? liveDraftOverride
        : (myTurn ? input.value : (activePlayer ? activePlayer.typing_draft || "" : ""));
      liveDraftEl.textContent = shownDraft ? shownDraft.toUpperCase() : "";

      clearNode(playersGrid);
      for (const p of players) {
        const isActive = !view.finished && p.user_id === view.active_player_id;
        const isOut = Boolean(p.eliminated || p.forfeited);
        let cls = "wb-player";
        if (isActive) cls += " wb-player--active";
        if (isOut) cls += " wb-player--out";
        const card = makeEl("div", cls);

        const head = makeEl("div", "wb-player__head");
        head.appendChild(makeEl("span", "wb-player__name", p.display_name || "Player"));
        const livesWrap = makeEl("div", "wb-lives");
        livesWrap.setAttribute("aria-label", `${p.lives || 0} lives`);
        const livesCount = Math.max(0, p.lives || 0);
        for (let i = 0; i < livesCount; i += 1) {
          livesWrap.appendChild(makeEl("span", "wb-life-dot"));
        }
        head.appendChild(livesWrap);
        card.appendChild(head);

        const stats = makeEl("div", "wb-player__stats tabular-nums");
        stats.appendChild(makeEl("span", "", `Words: ${p.accepted_words || 0}`));
        stats.appendChild(makeEl("span", "", `Streak: ${p.current_streak || 0}`));
        if (isOut) {
          stats.appendChild(makeEl("span", "badge badge--danger", p.forfeited ? "Left" : "Out"));
        }
        card.appendChild(stats);

        const litSet = new Set(Array.isArray(p.checklist) ? p.checklist : []);
        const remSet = Array.isArray(p.checklist_remaining) ? p.checklist_remaining : [];
        const allLetters = [...litSet, ...remSet].sort();
        if (allLetters.length > 0) {
          const checklist = makeEl("div", "wb-checklist");
          for (const ch of allLetters) {
            const lCls = litSet.has(ch) ? "wb-letter wb-letter--lit" : "wb-letter";
            checklist.appendChild(makeEl("span", lCls, ch));
          }
          card.appendChild(checklist);
        }

        playersGrid.appendChild(card);
      }

      renderFuse();
    }

    timerId = window.setInterval(renderFuse, 100);

    return {
      update(nextView) {
        const prevTurn = view ? view.turn_index : -1;
        view = nextView;
        if (view.turn_index !== prevTurn) {
          input.value = "";
          lastDraftSent = "";
          liveDraftOverride = null;
        }
        render();
      },
      event(evt) {
        if (!evt || !evt.type) return;
        const p = evt.payload || {};
        if (evt.type === "typing_update") {
          if (view && p.user_id === view.active_player_id && p.user_id !== currentUserId) {
            liveDraftOverride = p.draft || "";
            liveDraftEl.textContent = liveDraftOverride.toUpperCase();
          }
        } else if (evt.type === "invalid_word") {
          const msg = p.reason === "already_used"
            ? "Already used!"
            : p.reason === "missing_fragment"
              ? "Must contain the fragment!"
              : p.reason === "not_in_dictionary"
                ? "Not in dictionary!"
                : p.reason === "too_short"
                  ? "Word is too short."
                  : "Invalid word.";
          setFeedback(msg, "error");
          if (ctx.audioCue) ctx.audioCue("error");
        } else if (evt.type === "word_accepted") {
          const bonus = p.bonus_earned ? " +1 life bonus!" : "";
          setFeedback(`Accepted: ${(p.word || "").toUpperCase()}${bonus}`, "ok");
          if (ctx.audioCue) ctx.audioCue("correct");
        } else if (evt.type === "bomb_exploded") {
          setFeedback("Boom! A life was lost.", "error");
          arena.classList.add("wb-arena--boom");
          if (boomTimerId != null) window.clearTimeout(boomTimerId);
          boomTimerId = window.setTimeout(() => {
            boomTimerId = null;
            arena.classList.remove("wb-arena--boom");
          }, 400);
          if (ctx.audioCue) ctx.audioCue("error");
        }
      },
      unmount() {
        if (timerId != null) {
          window.clearInterval(timerId);
          timerId = null;
        }
        if (typingTimerId != null) {
          window.clearTimeout(typingTimerId);
          typingTimerId = null;
        }
        if (boomTimerId != null) {
          window.clearTimeout(boomTimerId);
          boomTimerId = null;
        }
      },
    };
  },
};
