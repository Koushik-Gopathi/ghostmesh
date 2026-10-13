import { useSyncExternalStore } from "react";

// The files the user picked to send. Lives outside the screens so the send
// screen and the progress screen both see the same list.

export type OutgoingFile = {
  /** The file's location on the phone. Also used as its unique id. */
  uri: string;
  name: string;
  bytes: number;
  mimeType: string | null;
};

let files: OutgoingFile[] = [];
const listeners = new Set<() => void>();

function set(next: OutgoingFile[]) {
  files = next;
  for (const listener of listeners) listener();
}

export function addToOutbox(picked: OutgoingFile[]) {
  const fresh = picked.filter((file) => !files.some((existing) => existing.uri === file.uri));
  if (fresh.length > 0) set([...files, ...fresh]);
}

export function removeFromOutbox(uri: string) {
  set(files.filter((file) => file.uri !== uri));
}

export function clearOutbox() {
  if (files.length > 0) set([]);
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function getFiles() {
  return files;
}

export function useOutbox(): OutgoingFile[] {
  return useSyncExternalStore(subscribe, getFiles, getFiles);
}

/** Picks an emoji for a file from its type, falling back to its extension. */
export function iconFor(file: Pick<OutgoingFile, "name" | "mimeType">): string {
  const type = file.mimeType ?? "";
  const extension = file.name.split(".").pop()?.toLowerCase() ?? "";

  if (type.startsWith("image/")) return "🖼️";
  if (type.startsWith("video/")) return "🎬";
  if (type.startsWith("audio/")) return "🎵";
  if (type === "application/pdf" || extension === "pdf") return "📕";
  if (["zip", "rar", "7z", "tar", "gz"].includes(extension)) return "🗜️";
  if (["doc", "docx", "txt", "md", "rtf"].includes(extension)) return "📝";
  if (["xls", "xlsx", "csv"].includes(extension)) return "📊";
  if (["ppt", "pptx"].includes(extension)) return "📽️";
  if (extension === "apk") return "📦";
  return "📄";
}
