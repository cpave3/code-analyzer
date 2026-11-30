export function resume(rows: Map<string, string>, id: string): string {
  return rows.get(trimmed(id)) ?? "none";
}

const trimmed = (id: string): string => id.trim();

export class Store {
  constructor(private rows: Map<string, string>) {}

  latest(id: string): string {
    return this.rows.get(this.key(id)) ?? "none";
  }

  private key(id: string): string {
    return id.trim().toLowerCase();
  }
}
