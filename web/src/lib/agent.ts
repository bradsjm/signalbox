/** Returns the label of an MCP client agent: `<name> <version>`, `<name>`, or `Unknown agent`. */
export function agentLabel(name: string | undefined, version: string | undefined): string {
  if (!name) {
    return "Unknown agent";
  }
  return version ? `${name} ${version}` : name;
}
