abstract class Shape {
  abstract area(): number;
}

class Square extends Shape {
  constructor(private side: number) {
    super();
  }
  area(): number {
    return this.side * this.side;
  }
}

function pad(s: string, width = 4): string {
  return s.padStart(width);
}

function label(name: string, upper: boolean): string {
  return upper ? name.toUpperCase() : name;
}

function sum(a: number, b: number, c: number): number {
  return a + b;
}

export function run(xs: number[]): string[] {
  const out: string[] = [];
  for (const x of xs) out.push(pad(String(x)), label("x", false));
  out.push(pad("total"), label("n", false), String(sum(1, 2, 3)), String(new Square(2).area()));
  return out;
}
