import * as assert from "node:assert/strict";
import { test } from "node:test";
import {
    assetStamp,
    compare,
    display,
    newestFirst,
    resolveAbbrev,
} from "../toolchain/buildid";

const a = { commit: "03947a7dcf1a0000", commitTime: "2026-12-16T10:00:00Z" };
const b = { commit: "ac0cdd45aaaa", commitTime: "2026-12-16T10:00:00Z" };
const c = { commit: "ffff00001111", commitTime: "2026-12-15T10:00:00Z" };

test("display and asset stamp use 12 hex digits and the UTC date", () => {
    assert.equal(display(a), "2026-12-16-03947a7dcf1a");
    assert.equal(assetStamp(a), "20261216-03947a7dcf1a");
});

test("the date is the UTC date, not the committer's local date", () => {
    const jst = {
        commit: "abcdef012345",
        commitTime: "2026-12-16T00:30:00+09:00",
    };
    assert.equal(display(jst), "2026-12-15-abcdef012345");
});

test("order is commit time, then hash, independent of input order", () => {
    const ids = (xs: (typeof a)[]) => newestFirst(xs).map((x) => x.commit);
    assert.deepEqual(ids([a, b, c]), ids([c, b, a]));
    assert.deepEqual(ids([a, b, c]), [b.commit, a.commit, c.commit]);
    assert.ok(compare(a, b) < 0);
    assert.ok(compare(c, a) < 0);
    assert.equal(compare(a, a), 0);
});

test("abbreviated hashes", () => {
    const all = [a, b, c];
    assert.equal(resolveAbbrev(all, "0394").kind, "found");
    assert.equal(resolveAbbrev(all, "03947A").kind, "found");
    assert.equal(resolveAbbrev(all, "dead").kind, "none");
    assert.equal(resolveAbbrev(all, "abc").kind, "invalid");
    assert.equal(resolveAbbrev(all, "zzzz").kind, "invalid");
    const amb = resolveAbbrev(
        [
            { commit: "aaaa1111", commitTime: a.commitTime },
            { commit: "aaaa2222", commitTime: a.commitTime },
        ],
        "aaaa",
    );
    assert.equal(amb.kind, "ambiguous");
});
