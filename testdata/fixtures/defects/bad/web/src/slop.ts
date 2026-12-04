function run(): number {
  // Changed to start at one, as requested.
  let total = 1;
  // increment the total
  total++;
  // total = total * 2;
  return total;
}

function flush(): void {
  throw new Error("not implemented");
}

async function load(): Promise<number> {
  let n = 0;
  try {
    n = await Promise.resolve(run());
  } catch (e) {
    console.error("load failed", e);
  }
  return n;
}

function size(): number {
  const seen = new Map<string, number>();
  if (!seen) {
    return 0;
  }
  return seen.size;
}

console.log(run());
console.log(size());
flush();
load().then((n) => console.log(n));

// ready alternates && and || four levels deep: readability/mixed-condition.
export const ready = (paid: boolean, packed: boolean, held: boolean, express: boolean) =>
  (paid && (packed || (express && !held))) || (express && held);

// label nests a ternary in another's true branch: readability/nested-ternary.
export const label = (paid: boolean, held: boolean, express: boolean) =>
  paid ? held ? "held" : express ? "express" : "standard" : "unpaid";

// reload's catch only rethrows: defensive/useless-catch.
export async function reload(): Promise<number> {
  try {
    return await load();
  } catch (e) {
    throw e;
  }
}

// positive spells out its condition's value: readability/redundant-boolean.
export const positive = (n: number) => (n > 0 ? true : false);

// unit's branches are the same: readability/identical-branches.
export const unit = (n: number) => (n > 1 ? "item" : "item");

// doubled names its result only to return it: readability/immediate-return.
export function doubled(n: number): number {
  const d = n * 2;
  return d;
}

// fetchCount logs the error and rethrows it: lost-errors/log-and-rethrow.
export async function fetchCount(): Promise<number> {
  try {
    return await load();
  } catch (e) {
    console.error("fetch failed", e);
    throw e;
  }
}

// Envelope has no members: incomplete/empty-class.
export class Envelope {}
