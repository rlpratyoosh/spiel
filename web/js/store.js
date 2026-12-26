import { isMuted } from "./audio.js";

const initialState = {
  user: null,
  games: [],
  room: null,
  gameState: null,
  muted: isMuted(),
};

let state = { ...initialState };
const listeners = new Set();

export function getState() {
  return state;
}

export function setState(patch) {
  state = { ...state, ...patch };
  for (const fn of listeners) {
    fn(state);
  }
}

export function subscribe(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
