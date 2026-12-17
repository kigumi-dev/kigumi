import * as assert from "node:assert/strict";
import { test } from "node:test";
import { satisfiesCompat } from "../toolchain/compat";
import { parseModCompat } from "../toolchain/modkg";

test("compiler compatibility is a dotted numeric minimum", () => {
    for (const [have, want, expected] of [
        ["0.2", "0.1", true],
        ["0.1", "0.2", false],
        ["0.10", "0.9", true],
        ["1", "1.0.0", true],
        ["1.0.1", "1", true],
        ["1.0", "1.0.1", false],
        ["unknown", "0.1", false],
        [undefined, "0.1", false],
        [undefined, undefined, true],
        ["0.1", "0.x", false],
    ] as const) {
        assert.equal(
            satisfiesCompat(have, want),
            expected,
            `${have} >= ${want}`,
        );
    }
});

test("mod.kg reads only the Module requirement", () => {
    for (const prefix of [
        '// kigumi: "99"\n',
        '# kigumi: "99"\n',
        '/* kigumi: "99" */',
        '/* nested /* comment */ kigumi: "99" */',
        'Require { name: "dep", kigumi: "99" }\n',
    ]) {
        assert.equal(
            parseModCompat(
                `${prefix}Module { name: "example", kigumi: "0.1" }`,
            ),
            "0.1",
        );
    }
    assert.equal(
        parseModCompat(
            'Module { name: "kigumi: \\"99\\"", kigumi: /* note */ "0.2" }',
        ),
        "0.2",
    );
    assert.equal(
        parseModCompat(
            'Module { name: "example", kigumi: "0.1" } // kigumi: "99"',
        ),
        "0.1",
    );
    assert.equal(parseModCompat('Module { name: "kigumi: 99" }'), undefined);
    assert.equal(
        parseModCompat('Module { name: "example", kigumi: "0.1"'),
        undefined,
    );
    assert.equal(parseModCompat('// Module { kigumi: "99" }'), undefined);
});
