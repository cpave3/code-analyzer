// A config file is loaded by its tool.
export function plugins(): string[] {
  return [base()];
}

function base(): string {
  return "react";
}
