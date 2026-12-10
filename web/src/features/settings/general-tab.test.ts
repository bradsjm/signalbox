/**
 * Contract: `hostList` turns the Extra allowed hosts text into the bare host names that the
 * gateway Host check compares: no scheme, port, path, or IPv6 brackets, lower case, no blank or
 * repeated lines. A line that is no host stays as typed, so the save reports its line.
 * Defect: a pasted URL or `host:port` reaches the API and fails, a repeat or a blank line shifts
 * the line number of a later error, or an invalid line silently disappears.
 * No stronger test covers this: the Go tests check the API validation, not the field transform.
 */
import { describe, expect, it } from "vitest";
import { hostList } from "./general-tab";

describe("hostList", () => {
  it("reduces each line to its host name and drops blank and repeated lines", () => {
    expect(
      hostList(
        [
          "https://MCP.Example.com:8443/path?q=1",
          "",
          "  10.0.0.5:8080  ",
          "mcp.example.com",
          "[::1]:8080",
          "user@intranet/",
          "\t",
        ].join("\n"),
      ),
    ).toEqual(["mcp.example.com", "10.0.0.5", "::1", "intranet"]);
  });

  it("keeps a line that does not parse as a host, so the API names its line", () => {
    expect(hostList("bad host\nBad*Host\n::1\nok.test")).toEqual([
      "bad host",
      "Bad*Host",
      "::1",
      "ok.test",
    ]);
  });
});
