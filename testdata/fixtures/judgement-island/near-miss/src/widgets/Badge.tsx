// A default export is loaded by its path (a page, a lazy component).
export default function Badge() {
  return <span>{label()}</span>;
}

function label(): string {
  return "new";
}
