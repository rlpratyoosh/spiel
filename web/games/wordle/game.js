const KEY_ROWS = [
  ["q", "w", "e", "r", "t", "y", "u", "i", "o", "p"],
  ["a", "s", "d", "f", "g", "h", "j", "k", "l"],
  ["enter", "z", "x", "c", "v", "b", "n", "m", "backspace"],
];

const STATE_RANK = {
  absent: 1,
  present: 2,
  correct: 3,
};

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

function formatSeconds(ms) {
  const totalSec = Math.max(0, Math.ceil(ms / 1000));
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

export default {
  slug: "wordle",
  themeClass: "theme-wordle",
  mount(containerEl, ctx) {
    clearNode(containerEl);

    let view = null;
    let draft = "";
    let submitting = false;
    let statusTone = "";
    let shakeRow = -1;
    let shakeTimerId = null;
    let timerId = null;
    const currentUserId = (ctx.currentUser && ctx.currentUser.id) || "";

    const root = makeEl("div", "wordle-root");

    const header = makeEl("div", "wordle-header");
    const titleGroup = makeEl("div", "wordle-title-group");
    const title = makeEl("h2", "wordle-title", "Wordle");
    const guessCounter = makeEl("span", "badge tabular-nums", "0 / 6");
    titleGroup.appendChild(title);
    titleGroup.appendChild(guessCounter);
    const timerEl = makeEl("div", "wordle-timer", "--:--");
    header.appendChild(titleGroup);
    header.appendChild(timerEl);

    const statusEl = makeEl("div", "wordle-status", "Guess the 5-letter word.");
    statusEl.setAttribute("role", "status");
    statusEl.setAttribute("aria-live", "polite");

    const layoutEl = makeEl("div", "wordle-layout");
    const playCol = makeEl("div", "wordle-play-col");
    const boardEl = makeEl("div", "wordle-board");
    boardEl.setAttribute("aria-label", "Wordle board");

    const rowEls = [];
    const tileEls = [];
    for (let r = 0; r < 6; r += 1) {
      const row = makeEl("div", "wordle-row");
      const rowTiles = [];
      for (let c = 0; c < 5; c += 1) {
        const tile = makeEl("div", "wordle-tile");
        row.appendChild(tile);
        rowTiles.push(tile);
      }
      boardEl.appendChild(row);
      rowEls.push(row);
      tileEls.push(rowTiles);
    }

    const kbEl = makeEl("div", "wordle-keyboard");
    const keyButtons = new Map();
    for (const rowKeys of KEY_ROWS) {
      const kbRow = makeEl("div", "wordle-kb-row");
      for (const k of rowKeys) {
        const isWide = k === "enter" || k === "backspace";
        const label = k === "backspace" ? "Del" : k === "enter" ? "Enter" : k.toUpperCase();
        const btn = makeEl("button", isWide ? "wordle-key wordle-key--wide" : "wordle-key", label);
        btn.type = "button";
        btn.dataset.key = k;
        btn.addEventListener("click", () => handleKey(k));
        kbRow.appendChild(btn);
        keyButtons.set(k, btn);
      }
      kbEl.appendChild(kbRow);
    }

    const mobileForm = makeEl("form", "wordle-mobile-form");
    mobileForm.setAttribute("novalidate", "");
    const mobileInput = makeEl("input", "wordle-mobile-input");
    mobileInput.type = "text";
    mobileInput.maxLength = 5;
    mobileInput.placeholder = "Type 5 letters";
    mobileInput.autocomplete = "off";
    mobileInput.spellcheck = false;
    mobileInput.setAttribute("autocapitalize", "characters");
    mobileInput.setAttribute("autocorrect", "off");
    mobileInput.setAttribute("enterkeyhint", "send");
    mobileInput.setAttribute("inputmode", "text");
    mobileInput.setAttribute("aria-label", "Guess a 5-letter word");
    const mobileSubmit = makeEl("button", "wordle-mobile-submit", "Guess");
    mobileSubmit.type = "submit";
    mobileForm.appendChild(mobileInput);
    mobileForm.appendChild(mobileSubmit);

    mobileInput.addEventListener("input", () => {
      if (!isInputAllowed()) {
        mobileInput.value = "";
        return;
      }
      const cleaned = mobileInput.value.replace(/[^a-zA-Z]/g, "").slice(0, 5);
      const upper = cleaned.toUpperCase();
      if (mobileInput.value !== upper) {
        mobileInput.value = upper;
      }
      const nextDraft = cleaned.toLowerCase();
      if (nextDraft !== draft) {
        draft = nextDraft;
        if (ctx.audioCue && nextDraft.length > 0) ctx.audioCue("click");
        renderBoard();
      }
    });

    mobileForm.addEventListener("submit", (evt) => {
      evt.preventDefault();
      handleKey("enter");
      if (isInputAllowed()) {
        mobileInput.focus();
      }
    });

    boardEl.addEventListener("click", () => {
      if (!isInputAllowed()) return;
      if (window.matchMedia && window.matchMedia("(max-width: 780px)").matches) {
        mobileInput.focus();
      }
    });

    playCol.appendChild(boardEl);
    playCol.appendChild(mobileForm);
    playCol.appendChild(kbEl);

    const oppPanel = makeEl("aside", "wordle-opponents");
    const oppTitle = makeEl("h3", "wordle-opponents__title", "Opponents");
    const oppList = makeEl("div");
    oppPanel.appendChild(oppTitle);
    oppPanel.appendChild(oppList);

    layoutEl.appendChild(playCol);
    layoutEl.appendChild(oppPanel);

    root.appendChild(header);
    root.appendChild(statusEl);
    root.appendChild(layoutEl);
    containerEl.appendChild(root);

    function isInputAllowed() {
      if (!view || view.finished) return false;
      if (!view.self) return false;
      return !view.self.finished;
    }

    function setStatus(msg, tone = "") {
      statusTone = tone;
      statusEl.textContent = msg;
      statusEl.className = tone ? `wordle-status wordle-status--${tone}` : "wordle-status";
    }

    function triggerShake(rowIdx) {
      shakeRow = rowIdx;
      renderBoard();
      if (shakeTimerId != null) {
        window.clearTimeout(shakeTimerId);
      }
      shakeTimerId = window.setTimeout(() => {
        shakeTimerId = null;
        if (shakeRow === rowIdx) {
          shakeRow = -1;
          if (rowEls[rowIdx]) {
            rowEls[rowIdx].classList.remove("wordle-row--shake");
          }
        }
      }, 360);
    }

    function handleKey(rawKey) {
      if (!isInputAllowed()) return;
      const key = String(rawKey || "").toLowerCase();
      if (key === "enter") {
        if (submitting) return;
        if (draft.length !== 5) {
          setStatus("Enter a 5-letter word.", "error");
          const currentRow = view.self.guesses.length;
          if (currentRow < 6) triggerShake(currentRow);
          if (ctx.audioCue) ctx.audioCue("error");
          return;
        }
        submitting = true;
        ctx.sendAction("guess", { word: draft });
        return;
      }
      if (key === "backspace") {
        if (draft.length > 0) {
          draft = draft.slice(0, -1);
          renderBoard();
        }
        return;
      }
      if (/^[a-z]$/.test(key) && draft.length < 5) {
        draft += key;
        if (ctx.audioCue) ctx.audioCue("click");
        renderBoard();
      }
    }

    function onKeyDown(evt) {
      if (evt.ctrlKey || evt.metaKey || evt.altKey) return;
      const tag = evt.target && evt.target.tagName ? evt.target.tagName.toLowerCase() : "";
      if (tag === "input" || tag === "textarea" || tag === "select") return;
      if (evt.key === "Enter") {
        evt.preventDefault();
        handleKey("enter");
      } else if (evt.key === "Backspace") {
        evt.preventDefault();
        handleKey("backspace");
      } else if (/^[a-zA-Z]$/.test(evt.key)) {
        handleKey(evt.key);
      }
    }

    window.addEventListener("keydown", onKeyDown);

    function renderTimer() {
      if (!view || !view.ends_at || view.finished) {
        timerEl.textContent = view && view.finished ? "Done" : "--:--";
        return;
      }
      const nowMs = ctx.serverNowMs ? ctx.serverNowMs() : Date.now();
      const endMs = Date.parse(view.ends_at);
      if (Number.isNaN(endMs)) {
        timerEl.textContent = "--:--";
        return;
      }
      timerEl.textContent = formatSeconds(endMs - nowMs);
    }

    function renderBoard() {
      const self = view && view.self ? view.self : null;
      const guesses = self && Array.isArray(self.guesses) ? self.guesses : [];
      const maxGuesses = (view && view.max_guesses) || 6;
      guessCounter.textContent = `${guesses.length} / ${maxGuesses}`;

      const keyStates = new Map();

      for (let r = 0; r < 6; r += 1) {
        rowEls[r].className = r === shakeRow ? "wordle-row wordle-row--shake" : "wordle-row";
        const g = guesses[r];
        const isCurrent = self && !self.finished && r === guesses.length;
        for (let c = 0; c < 5; c += 1) {
          const tile = tileEls[r][c];
          if (g) {
            const ch = (g.word && g.word[c]) ? g.word[c].toUpperCase() : "";
            const state = (g.tiles && g.tiles[c]) || "absent";
            tile.textContent = ch;
            tile.className = `wordle-tile wordle-tile--${state}`;
            const lower = ch.toLowerCase();
            if (lower && (!keyStates.has(lower) || STATE_RANK[state] > STATE_RANK[keyStates.get(lower)])) {
              keyStates.set(lower, state);
            }
          } else if (isCurrent && c < draft.length) {
            tile.textContent = draft[c].toUpperCase();
            tile.className = "wordle-tile wordle-tile--filled";
          } else {
            tile.textContent = "";
            tile.className = "wordle-tile";
          }
        }
      }

      const disabled = !isInputAllowed();
      for (const [k, btn] of keyButtons.entries()) {
        const isWide = k === "enter" || k === "backspace";
        const st = keyStates.get(k);
        let cls = isWide ? "wordle-key wordle-key--wide" : "wordle-key";
        if (st) cls += ` wordle-key--${st}`;
        btn.className = cls;
        btn.disabled = disabled;
      }

      const upperDraft = draft.toUpperCase();
      if (mobileInput.value !== upperDraft) {
        mobileInput.value = upperDraft;
      }
      mobileInput.disabled = disabled;
      mobileSubmit.disabled = disabled;
    }

    function renderOpponents() {
      const opponents = view && Array.isArray(view.opponents) ? view.opponents : [];
      if (opponents.length === 0) {
        oppPanel.hidden = true;
        layoutEl.className = "wordle-layout wordle-layout--solo";
        return;
      }
      oppPanel.hidden = false;
      layoutEl.className = "wordle-layout";
      clearNode(oppList);
      for (const opp of opponents) {
        const card = makeEl("div", "wordle-opp-card");
        const head = makeEl("div", "wordle-opp-card__head");
        head.appendChild(makeEl("span", "", opp.display_name || "Player"));
        const tag = opp.solved
          ? "Solved"
          : opp.failed
            ? "Missed"
            : opp.forfeited
              ? "Left"
              : `${opp.guesses_used || 0}/6`;
        head.appendChild(makeEl("span", "badge tabular-nums", tag));
        card.appendChild(head);

        const grid = makeEl("div", "wordle-opp-grid");
        const rows = Array.isArray(opp.rows) ? opp.rows : [];
        for (let r = 0; r < 6; r += 1) {
          const rowEl = makeEl("div", "wordle-opp-row");
          const tiles = rows[r] || [];
          for (let c = 0; c < 5; c += 1) {
            const st = tiles[c];
            const cellCls = st ? `wordle-opp-cell wordle-opp-cell--${st}` : "wordle-opp-cell";
            rowEl.appendChild(makeEl("div", cellCls));
          }
          grid.appendChild(rowEl);
        }
        card.appendChild(grid);
        oppList.appendChild(card);
      }
    }

    function updateStatusFromView(countIncreased = false) {
      if (!view) return;
      if (view.self && view.self.solved) {
        setStatus(`Solved in ${view.self.guesses_used}!`, "win");
      } else if (view.self && view.self.failed) {
        const ans = view.target_word ? ` Word: ${view.target_word.toUpperCase()}.` : "";
        const used = view.self.guesses_used || (Array.isArray(view.self.guesses) ? view.self.guesses.length : 0);
        const maxG = view.max_guesses || 6;
        const prefix = used < maxG ? "Time ran out." : "Out of guesses.";
        setStatus(`${prefix}${ans}`, "error");
      } else if (view.finished && view.target_word) {
        setStatus(`Match over. Word: ${view.target_word.toUpperCase()}.`, "");
      } else if (!view.self) {
        setStatus("Spectating match.", "");
      } else if (countIncreased && statusTone === "error") {
        setStatus("Guess the 5-letter word.", "");
      }
    }

    timerId = window.setInterval(renderTimer, 250);

    return {
      update(nextView) {
        const prevCount = view && view.self && Array.isArray(view.self.guesses) ? view.self.guesses.length : 0;
        view = nextView;
        const nextCount = view && view.self && Array.isArray(view.self.guesses) ? view.self.guesses.length : 0;
        const countIncreased = nextCount > prevCount;
        if (countIncreased) {
          draft = "";
          submitting = false;
        }
        renderBoard();
        renderOpponents();
        renderTimer();
        updateStatusFromView(countIncreased);
      },
      event(evt) {
        if (!evt || !evt.type) return;
        if (evt.type === "invalid_word") {
          submitting = false;
          const reason = evt.payload && evt.payload.reason;
          const msg = reason === "not_in_dictionary"
            ? "Not in word list."
            : reason === "must_be_5_letters"
              ? "Word must be 5 letters."
              : "Invalid guess.";
          setStatus(msg, "error");
          const currentRow = view && view.self && Array.isArray(view.self.guesses) ? view.self.guesses.length : 0;
          if (currentRow < 6) triggerShake(currentRow);
          if (ctx.audioCue) ctx.audioCue("error");
        } else if (evt.type === "guess_result") {
          if (evt.payload && evt.payload.user_id === currentUserId) {
            submitting = false;
            if (evt.payload.solved && ctx.audioCue) {
              ctx.audioCue("correct");
            }
          }
        }
      },
      unmount() {
        window.removeEventListener("keydown", onKeyDown);
        if (timerId != null) {
          window.clearInterval(timerId);
          timerId = null;
        }
        if (shakeTimerId != null) {
          window.clearTimeout(shakeTimerId);
          shakeTimerId = null;
        }
      },
    };
  },
};
