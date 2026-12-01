export function App() {
  return <Header />;
}

// Header is wired in by App, and uses Picker as a JSX tag, which wires Picker
// and what it uses.
function Header() {
  return <div title={measure().value}><Picker /></div>;
}

function caption(n: number): string {
  return `#${n}`;
}

function Picker() {
  return <span>{caption(3)}</span>;
}

// measure names Options only as a generic type, which wires Options and Size.
function measure(): Options<string> {
  return { value: "", size: { width: 0 } };
}

type Options<T> = { value: T; size: Size };

type Size = { width: number };
