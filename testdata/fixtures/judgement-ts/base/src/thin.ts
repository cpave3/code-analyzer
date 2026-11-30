export function resume(rows: Map<string, string>, id: string): string {
  return rows.get(id.trim()) ?? "none";
}

export class Store {
  constructor(private rows: Map<string, string>) {}

  latest(id: string): string {
    return this.rows.get(id.trim().toLowerCase()) ?? "none";
  }
}
