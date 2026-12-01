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

console.log(run());
flush();
