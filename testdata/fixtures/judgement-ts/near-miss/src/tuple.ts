export interface Launch {
  engram: string;
  off: string;
}

export function start(launch: Launch, env: string[]): string {
  const { on, off } = partition(env, launch.engram);
  const [width, height] = size(launch.off);
  return `${on}${off}${width}${height}${list(launch, env)}${JSON.stringify(record(launch, env))}${JSON.stringify([frozen("a", "b"), frozen("c", "d")])}`;
}

// both values come from the one loop
function partition(env: string[], engram: string) {
  const on: string[] = [];
  const off: string[] = [];
  for (const e of env) {
    if (e.startsWith(engram)) {
      on.push(e);
    } else {
      off.push(e);
    }
  }
  return { on, off };
}

// both values are read from the same text
function size(text: string): [number, number] {
  const parts = text.split("x");
  const width = Number.parseInt(parts[0] ?? "", 10);
  const height = Number.parseInt(parts[1] ?? "", 10);
  return [width, height];
}

// a list, not a tuple: nothing takes it apart
function list(launch: Launch, env: string[]): string[] {
  const first = launch.off.trim();
  const second = env.join(":");
  const all = [first, second];
  return all;
}

// a readonly record, passed on whole: not a tuple
function frozen(a: string, b: string) {
  return { name: a.trim(), path: b.toLowerCase() } as const;
}

// one record, passed on whole
function record(launch: Launch, env: string[]) {
  const name = launch.off.trim();
  const path = env.join(":");
  const found = { name, path };
  return found;
}
