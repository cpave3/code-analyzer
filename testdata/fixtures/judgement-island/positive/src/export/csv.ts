export function toCsv(rows: string[][]): string {
  return rows.map(row).join("\n");
}

function row(cells: string[]): string {
  return cells.map((c) => JSON.stringify(c)).join(",");
}
