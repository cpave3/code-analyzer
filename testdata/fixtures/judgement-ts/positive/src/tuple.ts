export interface Launch {
  engram: string;
  off: string;
}

export function start(launch: Launch, env: string[]): string {
  const { engram, paths } = extras(launch, env);
  const [off, size] = tail(launch, env);
  const kept = fixed(launch.off, env.join(""));
  return `${engram}@${paths}${off}${size}${kept[0]}`;
}

export async function later(launch: Launch, env: string[]): Promise<string> {
  const pair = await awaited(launch.off, env.join(""));
  const inferred = literal(launch.off, env.join(""));
  return pair[0] + inferred[1] + arrow(launch.off, env.join(""))[0];
}

function fixed(a: string, b: string): readonly [string, string] {
  return [a.trim(), b.toLowerCase()];
}

async function awaited(a: string, b: string): Promise<[string, string]> {
  return [a.trim(), b.toLowerCase()];
}

const arrow = (a: string, b: string) => [a.trim(), b.toLowerCase()] as const;

function literal(a: string, b: string) {
  return [a.trim(), b.toLowerCase()] as const;
}

function extras(launch: Launch, env: string[]) {
  const engram = launch.engram.trim();
  const paths = env.join(":");
  return { engram, paths };
}

function tail(launch: Launch, env: string[]): [string, string] {
  return [launch.off.trim(), env.slice(1).join("")];
}
