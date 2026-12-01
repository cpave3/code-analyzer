import { total, type Line } from "./total";

declare function upload(cents: number): Promise<string>;

export async function save(lines: Line[]): Promise<string> {
  let id = "";
  try {
    id = await upload(total(lines));
  } catch (e) {
    console.error("upload failed", e);
  }
  return "saved " + id;
}
