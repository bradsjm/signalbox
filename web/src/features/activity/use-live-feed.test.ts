// Contract: the joined list of a live feed never grows past 500 rows and keeps the newest ones.
// Defect: `absorb` kept every joined live row, so an Activity page that stayed open used memory
// without limit.
// No stronger test covers it: no other test covers `use-live-feed.ts`.
import { describe, expect, it } from "vitest";
import { absorb } from "./use-live-feed";

/** Live item of the test feed. */
type Item = { id: string };

/** Returns the ID of a test item. */
const getId = (item: Item): string => item.id;

describe("absorb", () => {
  it("keeps the 500 newest joined rows", () => {
    // 501 live items, newest first: call-501 down to call-1.
    const live = Array.from({ length: 501 }, (_, index) => ({ id: `call-${501 - index}` }));

    const { state } = absorb(
      { joined: [], waiting: [], cursor: undefined },
      live,
      false,
      [],
      () => true,
      getId,
    );

    expect(state.joined).toHaveLength(500);
    expect(state.joined[0]).toEqual({ id: "call-501" });
    expect(state.joined[499]).toEqual({ id: "call-2" });
  });
});
