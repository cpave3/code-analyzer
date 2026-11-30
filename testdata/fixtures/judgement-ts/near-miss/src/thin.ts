export function resume(rows: Map<string, string>, id: string): string {
  return rows.get(shared(id)) ?? shared("none");
}

const shared = (id: string): string => id.trim();

// exported for other modules
export const fallback = (id: string): string => id.trim();

// passed as a callback, never called here
export const all = (ids: string[]): string[] => ids.map(lower);

const lower = (id: string): string => id.toLowerCase();

export class Store {
  constructor(private rows: Map<string, string>) {}

  latest(id: string): string {
    return this.rows.get(this.key(id)) ?? fallback("none");
  }

  // has more than a line or two of its own
  private key(id: string): string {
    let key = id.trim();
    key = key.replace("_", "-");
    key = key.replace("row.", "");
    return key.toLowerCase();
  }
}
