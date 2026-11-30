export interface Order {
  region: string;
  units: number;
  express: boolean;
  gift: boolean;
}

export function price(o: Order, unit: number): number {
  const fee = shipping(o);
  return o.units * unit + fee;
}

function shipping(o: Order): number {
  let fee = 5;
  if (o.region === "au" || o.region === "nz") {
    fee = 8;
  } else if (o.region === "eu") {
    fee = 12;
  }
  if (o.express && o.units > 3) {
    fee *= 3;
  } else if (o.express) {
    fee *= 2;
  }
  return fee;
}
