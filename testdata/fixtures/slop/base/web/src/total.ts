export interface Line {
  qty: number;
  cents: number;
}

/** The sum of the lines' prices, in cents. */
export function total(lines: Line[]): number {
  let sum = 0;
  for (const l of lines) {
    sum += l.qty * l.cents;
  }
  return sum;
}
