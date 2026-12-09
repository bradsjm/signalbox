// Contract: resource template URIs expand per RFC 6570 levels 1 to 3, so the Try runner reads the
// resource that the template names.
// Defect: a wrong prefix or separator for an operator, unencoded reserved characters in simple
// expansion, or an empty variable left in the URI.
// No stronger existing test covers this: the expander is new.
import { describe, expect, it } from "vitest";
import { expandTemplate, templateVariables } from "./uri-template";

/** Values of the RFC 6570 examples. */
const VALUES = { var: "value", hello: "Hello World!", path: "/foo/bar", x: "1024", y: "768" };

describe("expandTemplate", () => {
  it.each([
    ["{var}", "value"],
    ["{hello}", "Hello%20World%21"],
    ["{+path}/here", "/foo/bar/here"],
    ["{+hello}", "Hello%20World!"],
    ["X{#var}", "X#value"],
    ["X{.var}", "X.value"],
    ["X{.x,y}", "X.1024.768"],
    ["{/var,x}/here", "/value/1024/here"],
    ["{;x,y}", ";x=1024;y=768"],
    ["{?x,y}", "?x=1024&y=768"],
    ["?fixed=yes{&x}", "?fixed=yes&x=1024"],
    ["{var:3}", "val"],
    ["{var:30}", "value"],
    ["{/path*}", "/%2Ffoo%2Fbar"],
    ["repo://{empty}/x{?empty,x}", "repo:///x?x=1024"],
    ["echo://item/{id}", "echo://item/"],
  ])("expands %s", (template, expected) => {
    expect(expandTemplate(template, { ...VALUES, empty: "" })).toBe(expected);
  });

  it("encodes a slash and a space in simple expansion", () => {
    expect(expandTemplate("file:///{name}", { name: "a b/c" })).toBe("file:///a%20b%2Fc");
  });
});

describe("templateVariables", () => {
  it("lists unique names in order; only query variables are optional", () => {
    expect(templateVariables("x://{+a}/{b:3}{?c,a}{/d*}{&e}")).toEqual([
      { name: "a", required: true },
      { name: "b", required: true },
      { name: "c", required: false },
      { name: "d", required: true },
      { name: "e", required: false },
    ]);
  });
});
