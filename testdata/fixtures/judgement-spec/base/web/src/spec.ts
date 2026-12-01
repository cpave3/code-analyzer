export function run(xs: number[]): string[] {
  const out: string[] = [];
  for (const x of xs) out.push(String(x));
  return out;
}
