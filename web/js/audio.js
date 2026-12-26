const STORAGE_KEY = "spiel.audio.muted";
let audioCtx = null;
let mutedState = readInitialMute();

function readInitialMute() {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

function getContext() {
  if (audioCtx) return audioCtx;
  const Ctor = window.AudioContext || window.webkitAudioContext;
  if (!Ctor) return null;
  audioCtx = new Ctor();
  return audioCtx;
}

export function isMuted() {
  return mutedState;
}

export function setMuted(muted) {
  mutedState = Boolean(muted);
  try {
    window.localStorage.setItem(STORAGE_KEY, mutedState ? "1" : "0");
  } catch {
    // Ignore storage errors in restricted contexts.
  }
  return mutedState;
}

function playTone(ctx, freq, durationSec, type = "sine", gainPeak = 0.08, delaySec = 0) {
  const osc = ctx.createOscillator();
  const gain = ctx.createGain();
  const start = ctx.currentTime + delaySec;
  osc.type = type;
  osc.frequency.setValueAtTime(freq, start);
  gain.gain.setValueAtTime(0.0001, start);
  gain.gain.exponentialRampToValueAtTime(gainPeak, start + 0.015);
  gain.gain.exponentialRampToValueAtTime(0.0001, start + durationSec);
  osc.connect(gain);
  gain.connect(ctx.destination);
  osc.start(start);
  osc.stop(start + durationSec + 0.02);
}

export function playCue(name) {
  if (mutedState) return;
  const ctx = getContext();
  if (!ctx) return;
  if (ctx.state === "suspended") {
    ctx.resume().catch(() => {});
  }

  switch (name) {
    case "click":
      playTone(ctx, 520, 0.05, "triangle", 0.04);
      break;
    case "correct":
    case "win":
      playTone(ctx, 523.25, 0.14, "triangle", 0.07, 0);
      playTone(ctx, 659.25, 0.14, "triangle", 0.07, 0.09);
      playTone(ctx, 783.99, 0.24, "triangle", 0.08, 0.18);
      break;
    case "wrong":
    case "error":
      playTone(ctx, 220, 0.16, "sawtooth", 0.05, 0);
      playTone(ctx, 180, 0.2, "sawtooth", 0.05, 0.1);
      break;
    case "tick":
      playTone(ctx, 880, 0.035, "sine", 0.03);
      break;
    case "start":
      playTone(ctx, 440, 0.1, "triangle", 0.06, 0);
      playTone(ctx, 660, 0.18, "triangle", 0.07, 0.08);
      break;
    default:
      playTone(ctx, 480, 0.08, "sine", 0.04);
      break;
  }
}
