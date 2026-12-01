import { pad } from "./util";

export function greet(name: string): string {
  return `hello ${pad(name)}`;
}
