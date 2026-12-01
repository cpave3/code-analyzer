export interface Line {
  sku: string;
  units: number;
  cents: number;
  gift: boolean;
}

export function retailTotal(lines: Line[]): number {
  let total = 0;
  for (const l of lines) {
    if (l.units <= 0) {
      continue;
    }
    total += l.units * l.cents;
    if (l.gift) {
      total += 175; // a literal: the structure is the same
    }
  }
  return total;
}

export function wholesaleTotal(lines: Line[]): number {
  let sum = 0;
  for (const x of lines) {
    if (x.units <= 0) {
      continue;
    }
    sum += x.units * x.cents;
    if (x.gift) {
      sum += 90;
    }
  }
  return sum;
}

export function packHome(l: Line): string {
  if (l.units > 10) {
    return `pallet:${l.sku}`;
  } else if (l.units > 1) {
    return `box:${l.sku}`;
  } else if (l.gift) {
    return `wrap:${l.sku}`;
  } else if (l.units === 0) {
    return "";
  }
  return `bag:${l.sku}`;
}

export function packAbroad(l: Line): string {
  if (l.units > 20) {
    return `crate:${l.sku}`;
  } else if (l.units > 2) {
    return `carton:${l.sku}`;
  } else if (l.gift) {
    return `wrap:${l.sku}`;
  } else if (l.units === 0) {
    return "";
  }
  return `parcel:${l.sku}`;
}
