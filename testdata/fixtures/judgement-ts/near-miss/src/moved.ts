export interface Order {
  region: string;
  units: number;
  express: boolean;
  gift: boolean;
}

const fees: Record<string, number> = { au: 8, nz: 8, eu: 12 };

export function price(o: Order, unit: number): number {
  const fee = shipping(o);
  return o.units * unit + fee;
}

// worked out another way
function shipping(o: Order): number {
  const base = fees[o.region] ?? 5;
  const rates = [1, 2, 3];
  const step = Number(o.express) + Number(o.express && o.units > 3);
  const rate = rates[step] ?? 1;
  return base * rate;
}
