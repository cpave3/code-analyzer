export function pad(s: string): string {
  return s.padStart(8);
}

// trimAll is new, and index.ts, which existed before, now calls it.
export function trimAll(s: string): string {
  return squash(s.trim());
}

function squash(s: string): string {
  return s.replace(/\s+/g, " ");
}
