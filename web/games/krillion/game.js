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
  slug: "krillion",
  themeClass: "theme-krillion",
  mount(containerEl, ctx) {
    clearNode(containerEl);

    let view = null;
    let feedbackText = "";
    let feedbackTone = "";
    let timerId = null;

    const currentUserId = (ctx.currentUser && ctx.currentUser.id) || "";

    const root = makeEl("div", "krillion-root");

    const header = makeEl("div", "krillion-header");
    const titleGroup = makeEl("div", "krillion-title-group");
    titleGroup.appendChild(makeEl("h2", "krillion-title", "Krillion"));
    const roundBadge = makeEl("span", "badge tabular-nums", "Round 1 / 7");
    titleGroup.appendChild(roundBadge);
    const timerEl = makeEl("div", "krillion-timer", "--s");
    header.appendChild(titleGroup);
    header.appendChild(timerEl);

    const progressEl = makeEl("progress", "krillion-progress");
    progressEl.max = 100;
    progressEl.value = 100;

    const promptCard = makeEl("div", "krillion-prompt-card");
    const phaseTag = makeEl("div", "krillion-phase-tag", "Loading");
    const promptEl = makeEl("h3", "krillion-prompt", "Preparing dive prompt...");
    promptCard.appendChild(phaseTag);
    promptCard.appendChild(promptEl);

    const form = makeEl("form", "krillion-form");
    const input = makeEl("input", "krillion-input");
    input.type = "text";
    input.autocomplete = "off";
    input.maxLength = 120;
    input.placeholder = "Type a rare valid answer...";
    const submitBtn = makeEl("button", "krillion-submit", "Dive");
    submitBtn.type = "submit";
    form.appendChild(input);
    form.appendChild(submitBtn);

    const metaRow = makeEl("div", "krillion-meta-row");
    const attemptsEl = makeEl("span", "tabular-nums", "");
    const feedbackEl = makeEl("span", "krillion-feedback", "");
    feedbackEl.setAttribute("role", "status");
    feedbackEl.setAttribute("aria-live", "polite");
    metaRow.appendChild(attemptsEl);
    metaRow.appendChild(feedbackEl);

    const sonarList = makeEl("div", "krillion-sonar-list");

    const actionsEl = makeEl("div", "krillion-actions");
    const nextRoundBtn = makeEl("button", "krillion-submit", "Next round");
    nextRoundBtn.type = "button";
    nextRoundBtn.hidden = true;
    nextRoundBtn.addEventListener("click", () => {
      ctx.sendAction("next_round", {});
      if (ctx.audioCue) ctx.audioCue("click");
    });
    actionsEl.appendChild(nextRoundBtn);

    root.appendChild(header);
    root.appendChild(progressEl);
    root.appendChild(promptCard);
    root.appendChild(form);
    root.appendChild(metaRow);
    root.appendChild(sonarList);
    root.appendChild(actionsEl);
    containerEl.appendChild(root);

    function setFeedback(text, tone = "") {
      feedbackText = text;
      feedbackTone = tone;
      feedbackEl.textContent = text;
      feedbackEl.className = tone ? `krillion-feedback krillion-feedback--${tone}` : "krillion-feedback";
    }

    const encoder = typeof TextEncoder === "function" ? new TextEncoder() : null;

    form.addEventListener("submit", (evt) => {
      evt.preventDefault();
      if (!view || view.phase !== "active" || view.finished) return;
      const answer = input.value.trim();
      if (!answer) {
        setFeedback("Enter an answer first.", "error");
        return;
      }
      const byteLen = encoder ? encoder.encode(answer).length : answer.length;
      if (byteLen > 120) {
        setFeedback("Answer is too long (max 120 bytes).", "error");
        if (ctx.audioCue) ctx.audioCue("error");
        return;
      }
      ctx.sendAction("submit_answer", { answer });
      if (ctx.audioCue) ctx.audioCue("click");
    });

    function renderTimer() {
      if (!view || !view.phase_ends_at || view.finished) {
        timerEl.textContent = view && view.finished ? "Done" : view && view.phase === "reveal" ? "Reveal" : "--s";
        progressEl.value = 0;
        return;
      }
      const nowMs = ctx.serverNowMs ? ctx.serverNowMs() : Date.now();
      const endMs = Date.parse(view.phase_ends_at);
      if (Number.isNaN(endMs)) {
        timerEl.textContent = "--s";
        return;
      }
      const remMs = Math.max(0, endMs - nowMs);
      const totalSec = view.phase === "preview" ? (view.preview_seconds || 3) : (view.round_seconds || 25);
      const totalMs = Math.max(1000, totalSec * 1000);
      timerEl.textContent = `${Math.ceil(remMs / 1000)}s`;
      progressEl.max = 100;
      progressEl.value = Math.min(100, Math.max(0, Math.round((remMs / totalMs) * 100)));
    }

    function render() {
      if (!view) return;
      const totalRounds = view.total_rounds || 7;
      const roundNum = Math.min(totalRounds, (view.current_round || 0) + 1);
      roundBadge.textContent = `Round ${roundNum} / ${totalRounds}`;

      if (view.phase === "preview") {
        phaseTag.textContent = "Get ready";
      } else if (view.phase === "active") {
        phaseTag.textContent = "Dive active";
      } else if (view.phase === "reveal") {
        phaseTag.textContent = "Sonar reveal";
      } else {
        phaseTag.textContent = "Dive complete";
      }
      promptEl.textContent = view.prompt_text || "";

      const players = Array.isArray(view.players) ? view.players : [];
      const self = players.find((p) => p.user_id === currentUserId) || null;
      const canSubmit = view.phase === "active" && !view.finished && self && !self.locked && !self.forfeited;

      input.disabled = !canSubmit;
      submitBtn.disabled = !canSubmit;

      if (self) {
        const rem = typeof self.attempts_remaining === "number" ? self.attempts_remaining : (view.max_attempts || 8);
        if (self.locked && view.phase === "active") {
          attemptsEl.textContent = self.submitted_text
            ? `Locked: ${self.submitted_text}`
            : rem === 0
              ? "Out of attempts"
              : "Locked in";
        } else {
          attemptsEl.textContent = `Attempts left: ${rem}`;
        }
      } else {
        attemptsEl.textContent = "Spectating";
      }

      const showNext = view.phase === "reveal" && !view.finished && (view.mode === "solo" || view.mode === "daily");
      nextRoundBtn.hidden = !showNext;

      clearNode(sonarList);
      const sorted = [...players].sort((a, b) => (b.total_score || 0) - (a.total_score || 0));
      for (const p of sorted) {
        const isSelf = p.user_id === currentUserId;
        const row = makeEl("div", isSelf ? "krillion-player krillion-player--self" : "krillion-player");

        const left = makeEl("div", "krillion-player__left");
        left.appendChild(makeEl("span", "krillion-player__name", p.display_name || "Diver"));
        if (p.forfeited) {
          left.appendChild(makeEl("span", "badge badge--warning", "Left"));
        } else if (view.phase === "active" && p.locked) {
          left.appendChild(makeEl("span", "badge badge--success", "Locked"));
        } else if (view.phase === "active") {
          left.appendChild(makeEl("span", "badge", "Thinking"));
        }

        const right = makeEl("div", "krillion-player__right");
        if (view.phase === "reveal" || view.phase === "finished") {
          const tier = p.tier_name || "Miss";
          const isMiss = tier === "Miss";
          const tierCls = p.collision
            ? "krillion-tier krillion-tier--collision"
            : isMiss
              ? "krillion-tier krillion-tier--miss"
              : "krillion-tier";
          const label = p.collision ? `${tier} (Collision)` : tier;
          right.appendChild(makeEl("span", tierCls, label));
          if (typeof p.depth_m === "number" && p.depth_m > 0) {
            const pts = typeof p.points === "number" && p.points > 0 ? ` (+${p.points} pts)` : "";
            right.appendChild(makeEl("span", "badge tabular-nums", `+${p.depth_m}m${pts}`));
          }
        }
        right.appendChild(makeEl("span", "krillion-depth", `${p.total_depth_m || 0}m`));

        row.appendChild(left);
        row.appendChild(right);
        sonarList.appendChild(row);
      }

      if (view.phase === "preview" && !feedbackText) {
        setFeedback("Read the prompt. Input opens in a moment.");
      } else if (view.phase === "reveal" && feedbackTone === "error") {
        setFeedback("");
      }
      renderTimer();
    }

    timerId = window.setInterval(renderTimer, 200);

    return {
      update(nextView) {
        const prevRound = view ? view.current_round : -1;
        const prevPhase = view ? view.phase : "";
        view = nextView;
        if (view.current_round !== prevRound || (prevPhase !== "active" && view.phase === "active")) {
          input.value = "";
          setFeedback("");
        } else if (prevPhase !== "reveal" && view.phase === "reveal") {
          input.value = "";
        }
        render();
        if (prevPhase !== "active" && view.phase === "active" && !input.disabled) {
          input.focus();
        }
      },
      event(evt) {
        if (!evt || !evt.type) return;
        if (evt.type === "invalid_answer") {
          const reason = evt.payload && evt.payload.reason;
          const msg = reason === "too_long"
            ? "Answer is too long (max 120 bytes)."
            : reason === "preview_phase"
              ? "Wait for the dive to begin."
              : "Answer not recognized. Try again.";
          setFeedback(msg, "error");
          if (ctx.audioCue) ctx.audioCue("error");
        } else if (evt.type === "rate_limited") {
          setFeedback("Too fast. Wait a moment.", "error");
        } else if (evt.type === "round_reveal") {
          if (ctx.audioCue && view && Array.isArray(view.players)) {
            const self = view.players.find((p) => p.user_id === currentUserId);
            ctx.audioCue(self && self.depth_m > 0 ? "correct" : "error");
          }
        } else if (evt.type === "round_advance") {
          input.value = "";
          setFeedback("");
        }
      },
      unmount() {
        if (timerId != null) {
          window.clearInterval(timerId);
          timerId = null;
        }
      },
    };
  },
};
