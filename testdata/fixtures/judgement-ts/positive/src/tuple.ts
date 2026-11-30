export interface Launch {
  engram: string;
  off: string;
}

export function start(launch: Launch, env: string[]): string {
  const { engram, paths } = extras(launch, env);
  const [off, size] = tail(launch, env);
  return `${engram}@${paths}${off}${size}`;
}

function extras(launch: Launch, env: string[]) {
  const engram = launch.engram.trim();
  const paths = env.join(":");
  return { engram, paths };
}

function tail(launch: Launch, env: string[]): [string, string] {
  return [launch.off.trim(), env.slice(1).join("")];
}
