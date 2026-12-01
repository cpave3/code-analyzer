function run(): number {
  // Changed to start at one, as requested.
  let total = 1;
  // increment the total
  total++;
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

console.log(run());
flush();
load().then((n) => console.log(n));
