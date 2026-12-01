import { pad, trimAll } from "./util";

export function greet(name: string): string {
  return `hello ${pad(trimAll(name))}`;
}

// The package entry (package.json main) exports farewell: outside code may
// call it.
export function farewell(name: string): string {
  return wrap(name);
}

function wrap(s: string): string {
  return `bye ${s}`;
}
