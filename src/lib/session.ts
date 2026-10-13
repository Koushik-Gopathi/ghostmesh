import { useSyncExternalStore } from "react";

import type { RoomLink } from "./room-link";

// The current room lives only in this module's memory: never in route params,
// storage, or logs. Closing the app clears it.
//
// Screens must NOT read `current` directly during render. React (and React
// Compiler) cannot see a plain variable change, so it may serve a stale cached
// render. Screens call useSession() instead, and React subscribes to changes.
let current: RoomLink | null = null;

const listeners = new Set<() => void>();

function emit() {
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function startSession(link: RoomLink) {
  current = link;
  emit();
}

export function endSession() {
  if (!current) return;
  current = null;
  emit();
}

/** For code outside React (callbacks, helpers). Screens should use useSession(). */
export function getSession(): RoomLink | null {
  return current;
}

/** The React-friendly way to read the room: re-renders when it changes. */
export function useSession(): RoomLink | null {
  return useSyncExternalStore(subscribe, getSession, getSession);
}
