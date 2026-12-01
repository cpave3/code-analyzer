import type { Line } from "./total";

export function bySku(lines: (Line & { sku: string })[]): Map<string, number> {
  const out = new Map<string, number>();
  if (!out) {
    return new Map();
  }
  for (const l of lines) {
    out.set(l.sku, (out.get(l.sku) ?? 0) + l.qty);
  }
  return out;
}
