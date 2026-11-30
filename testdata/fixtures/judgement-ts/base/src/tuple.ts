export interface Launch {
  engram: string;
  off: string;
}

export function start(launch: Launch, env: string[]): string {
  const engram = launch.engram.trim();
  const paths = env.join(":");
  return `${engram}@${paths}`;
}
