"use strict";

const assert = require("node:assert/strict");
const { createHash } = require("node:crypto");
const { readFileSync } = require("node:fs");
const { join } = require("node:path");
const { test } = require("node:test");

const root = join(__dirname, "..");
const bytes = (...parts) => readFileSync(join(root, ...parts));
const receipt = JSON.parse(bytes("site", "examples", "receipt.json"));
const pairs = JSON.parse(bytes("site", "examples", "pairs.json"));
const sha256 = (...parts) => createHash("sha256").update(bytes(...parts)).digest("hex");

test("browser receipt keeps exact downloadable evidence identities", () => {
  assert.equal(receipt.format, "hgnc-release-audit/report-v1");
  assert.equal(receipt.source_manifest_sha256, sha256("examples", "sources.json"));
  assert.equal(receipt.results_sha256, sha256("examples", "results.tsv"));
  assert.equal(receipt.group_impact.membership_sha256, sha256("examples", "memberships.tsv"));
  assert.deepEqual(receipt.comparison, { baseline: "2024-10-01", candidate: "2026-10-06" });
});

test("worked audit keeps duplicate results and separates provider outcomes", () => {
  assert.deepEqual(receipt.summary, { rows: 8, changed: 5, needs_attention: 7 });
  const renameRows = receipt.rows.filter((row) => row.identifier === "N6AMT1");
  assert.deepEqual(renameRows.map((row) => row.line), [2, 3]);
  for (const row of renameRows) {
    assert.equal(row.before.matches[0].id, "HGNC:16021");
    assert.equal(row.after.matches[0].symbol, "HEMK2");
  }
  const after = (id) => receipt.rows.find((row) => row.identifier === id).after;
  assert.deepEqual(after("PDK1").matches.map((match) => match.id), ["HGNC:8809", "HGNC:8816"]);
  assert.equal(after("HGNC:37464").state, "withdrawn");
  assert.equal(after("HGNC:10458").state, "merged_or_split");
  assert.deepEqual(after("HGNC:10458").matches, []);
  assert.equal(after("HGNC:0").state, "not_seen");
});

test("strict group joins preserve exact totals and removed source lines", () => {
  assert.equal(receipt.group_impact.includePreviousSymbols, false);
  const group = receipt.group_impact.groups[0];
  assert.deepEqual(group.before.rows, [2, 3, 4, 5]);
  assert.deepEqual(group.after.rows, [4, 5]);
  assert.equal(group.before.weightSum, "5");
  assert.equal(group.after.weightSum, "3");
  assert.deepEqual(group.removedRows, [2, 3]);
});

test("paired viewer example preserves the pinned CLI receipt and both lookup outcomes", () => {
  assert.equal(pairs.format, "hgnc-release-audit/pairs-v1");
  assert.equal(pairs.source_manifest_sha256, sha256("examples", "pairs-sources.json"));
  assert.equal(pairs.pairs_sha256, sha256("examples", "pairs.tsv"));
  assert.deepEqual(pairs.comparison, { baseline: "2024-07-02", candidate: "2024-10-01" });
  assert.deepEqual(pairs.summary, { rows: 5, needs_attention: 4 });
  assert.deepEqual(pairs.rows.map(({ before, after }) => [before.state, after.state]), [
    ["approved", "approved"], ["approved", "previous_symbol"],
    ["ambiguous_supported", "ambiguous_supported"], ["mismatch", "mismatch"],
    ["unresolved", "unresolved"],
  ]);
  const ambiguous = pairs.rows[2].after;
  assert.deepEqual(ambiguous.symbol.matches.map((match) => match.id), ["HGNC:15822", "HGNC:4848"]);
  assert.equal(ambiguous.accession.matches[0].id, "HGNC:15822");
  const conflict = pairs.rows[3].after;
  assert.equal(conflict.symbol.matches[0].id, "HGNC:1100");
  assert.equal(conflict.accession.matches[0].id, "HGNC:15822");
});
