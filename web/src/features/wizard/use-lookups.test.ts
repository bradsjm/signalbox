// Contract: `imageLookup` picks the lookup of the image field from its text: tags of the
// repository when a ":" follows the last "/", a Docker Hub name search for 2 or more characters
// without a registry host, and no lookup for a digest, a registry host without a tag, or 1 character.
// Defect: a port such as localhost:5000 read as a tag, a digest sent as a tag prefix, or a private
// registry name sent to the Docker Hub search makes the field show wrong suggestions or send a
// private image name to Docker Hub.
// No stronger test covers it: the Go lookup tests start from the API parameters, not the typed text.
import { describe, expect, it } from "vitest";
import { imageLookup } from "./use-lookups";

describe("imageLookup", () => {
  it.each([
    ["mcp/fetch", { kind: "images", query: "mcp/fetch" }],
    [" po ", { kind: "images", query: "po" }],
    ["p", null],
    ["", null],
    ["postgres:", { kind: "tags", image: "postgres", prefix: "" }],
    ["postgres:16", { kind: "tags", image: "postgres", prefix: "16" }],
    ["ghcr.io/acme/server:1.", { kind: "tags", image: "ghcr.io/acme/server", prefix: "1." }],
    ["localhost:5000/x", null],
    ["localhost:5000/x:2", { kind: "tags", image: "localhost:5000/x", prefix: "2" }],
    ["localhost/x", null],
    ["ghcr.io/acme/server", null],
    ["mcp/fetch@sha256:abc", null],
  ])("reads %j", (text, want) => {
    expect(imageLookup(text)).toEqual(want);
  });
});
