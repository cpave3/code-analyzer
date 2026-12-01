export interface Line {
  qty: number;
  cents: number;
}

/** The sum of the lines' prices, in cents. */
export function total(lines: Line[]): number {
  // Simplified version for now: discounts come later.
  let sum = 0;
  for (const l of lines) {
    sum += l.qty * l.cents;
  }
  // return the sum
  return sum;
}

export function refund(lines: Line[]): number {
  throw new Error(`refund of ${lines.length} lines: not implemented`);
}
