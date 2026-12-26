// Turns 4404019 into "4.2 MB". Used by every file list and progress screen.
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

/** Speed so far, and how long the rest will take at that speed. */
export function transferRate(
  sentBytes: number,
  totalBytes: number,
  elapsedMs: number,
): { bytesPerSecond: number; secondsLeft: number | null } {
  if (elapsedMs <= 0 || sentBytes <= 0) return { bytesPerSecond: 0, secondsLeft: null };
  const bytesPerSecond = sentBytes / (elapsedMs / 1000);
  return { bytesPerSecond, secondsLeft: Math.max(0, totalBytes - sentBytes) / bytesPerSecond };
}

/** "16 s left", "2 min left", or "" when there is no estimate yet. */
export function formatSecondsLeft(seconds: number | null): string {
  if (seconds === null) return "";
  if (seconds < 1) return "almost done";
  if (seconds < 60) return `${Math.round(seconds)} s left`;
  return `${Math.round(seconds / 60)} min left`;
}
