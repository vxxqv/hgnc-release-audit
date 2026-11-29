"use strict";

const MAX_MIB = 32;
const MAX_BYTES = MAX_MIB * 1024 * 1024;
const PAGE_SIZE = 25;
const REPORT_FORMAT = "hgnc-release-audit/report-v1";
const PAIRS_FORMAT = "hgnc-release-audit/pairs-v1";
const examples = {
  audit: { button: "open-example", file: "receipt.json", label: "Worked example · synthetic input rows, archived releases" },
  pairs: { button: "open-pair-example", file: "pairs.json", label: "Paired example · synthetic input rows, archived releases" },
};
const el = (id) => document.getElementById(id);
const stateLabels = {
  unique: "Unique",
  ambiguous: "Ambiguous",
  not_seen: "Not seen",
  withdrawn: "Withdrawn",
  merged_or_split: "Merged or split",
};
const matchLabels = {
  stable_id: "stable ID",
  approved_symbol: "approved symbol",
  previous_symbol: "previous symbol",
  alias: "alias",
};
const kindLabels = { hgnc_id: "HGNC ID", symbol: "Symbol" };
const pairStates = {
  approved: { label: "Approved pair", tone: "" },
  previous_symbol: { label: "Previous symbol", tone: "review" },
  alias: { label: "Alias", tone: "review" },
  ambiguous_supported: { label: "Ambiguous · ID supported", tone: "review" },
  mismatch: { label: "Different accession", tone: "alert" },
  unresolved: { label: "Unresolved", tone: "neutral" },
};
const changeLabels = {
  state_changed: "Resolution changed",
  candidate_ids_changed: "Candidate IDs changed",
  approved_symbol_changed: "Approved symbol changed",
  match_evidence_changed: "Match evidence changed",
  withdrawal_changed: "Withdrawal record changed",
  pair_status_changed: "Pair status changed",
};
const formatCount = new Intl.NumberFormat("en");

let active;
let pageIndex = 0;
let loadVersion = 0;

function create(tag, value = "", className = "") {
  const node = document.createElement(tag);
  node.textContent = value;
  if (className) node.className = className;
  return node;
}

function requiredText(value) {
  if (typeof value !== "string" || !value.trim() || value.length > 4096) {
    throw new Error("Receipt text fields must be nonempty strings.");
  }
  return value;
}

function textList(values) {
  if (values == null) return [];
  if (!Array.isArray(values)) throw new Error("Expected a list in the receipt.");
  return values.map(requiredText);
}

function readResolution(value) {
  if (!value || typeof value !== "object" || !Object.hasOwn(stateLabels, value.state)) {
    throw new Error("A row is missing a supported resolution.");
  }
  const matches = value.matches ?? [];
  if (!Array.isArray(matches)) throw new Error("Expected a list of candidate records.");
  let withdrawal = null;
  if (value.withdrawal) {
    const record = value.withdrawal;
    const replacements = record.replacements ?? [];
    if (!Array.isArray(replacements)) throw new Error("Expected a list of replacement candidates.");
    withdrawal = {
      id: requiredText(record.id),
      symbol: requiredText(record.symbol),
      status: requiredText(record.status),
      replacements: replacements.map((candidate) => ({
        id: requiredText(candidate?.id),
        symbol: requiredText(candidate?.symbol),
        status: requiredText(candidate?.status),
      })),
    };
  }
  return {
    state: value.state,
    matches: matches.map((match) => ({
      id: requiredText(match?.id),
      symbol: requiredText(match?.symbol),
      matchedBy: textList(match?.matchedBy),
    })),
    withdrawal,
  };
}

function labelChange(value) {
  if (Object.hasOwn(changeLabels, value)) return changeLabels[value];
  const text = value.replaceAll("_", " ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function readGroupImpact(value, reportRows) {
  if (value == null) return null;
  if (typeof value.includePreviousSymbols !== "boolean" || typeof value.weightProvided !== "boolean" ||
      !Number.isSafeInteger(value.membershipCount) || value.membershipCount < 0 ||
      !Array.isArray(value.groups)) {
    throw new Error("The group join evidence is incomplete.");
  }
  const inputLines = new Set(reportRows.map((row) => row.line));
  function readLines(lines) {
    if (!Array.isArray(lines) || lines.some((line) => !inputLines.has(line))) {
      throw new Error("Group join evidence refers to an invalid input line.");
    }
    return lines;
  }
  function readSide(side) {
    return {
      rows: readLines(side?.rows),
      weight: side.weightSum === null ? null : requiredText(side.weightSum),
      missing: readLines(side.missingWeightRows),
    };
  }
  return {
    sha256: requiredText(value.membership_sha256),
    includePreviousSymbols: value.includePreviousSymbols,
    membershipCount: value.membershipCount,
    weightProvided: value.weightProvided,
    groups: value.groups.map((group) => ({
      id: requiredText(group?.groupId),
      before: readSide(group.before),
      after: readSide(group.after),
      added: readLines(group.addedRows),
      removed: readLines(group.removedRows),
    })),
  };
}

function findableText(...findings) {
  return findings.flatMap((result) => {
    const withdrawal = result.withdrawal;
    const records = withdrawal ? [...result.matches, withdrawal, ...withdrawal.replacements] : result.matches;
    return records.flatMap(({ id, symbol }) => [id, symbol]);
  });
}

function readAuditRow(row) {
  const before = readResolution(row?.before);
  const after = readResolution(row?.after);
  const identifier = requiredText(row.identifier);
  const rowId = requiredText(row.row_id);
  if (!Array.isArray(row.changes) || typeof row.needs_attention !== "boolean" ||
      !Number.isSafeInteger(row.line) || row.line < 1) {
    throw new Error("A row is missing its input line, changes, or review flag.");
  }
  return {
    rowId, identifier, kind: requiredText(row.kind), line: row.line, before, after,
    changes: textList(row.changes), review: row.needs_attention,
    searchable: [identifier, rowId, ...findableText(before, after)].map((value) => value.toLowerCase()),
    weight: row.weight == null ? "" : requiredText(row.weight),
  };
}

function readPairFinding(value) {
  if (!Object.hasOwn(pairStates, value?.state) ||
      !Array.isArray(value.accession?.matches) || !Array.isArray(value.symbol?.matches)) {
    throw new Error("A pair is missing its status or separate lookup evidence.");
  }
  return { state: value.state, accession: readResolution(value.accession), symbol: readResolution(value.symbol) };
}

function readPairRow(row) {
  const before = readPairFinding(row?.before);
  const after = readPairFinding(row?.after);
  const identifier = requiredText(row.symbol);
  const accession = requiredText(row.hgnc_id);
  const rowId = requiredText(row.row_id);
  const review = before.state !== "approved" || after.state !== "approved";
  if (!Number.isSafeInteger(row.line) || row.line < 2 || row.needs_attention !== review) {
    throw new Error("A pair has an invalid input line or review flag.");
  }
  const searchable = [identifier, accession, rowId, ...findableText(before.symbol, before.accession, after.symbol, after.accession)]
    .map((value) => value.toLowerCase());
  const changes = before.state === after.state ? [] : ["pair_status_changed"];
  return { rowId, identifier, accession, line: row.line, before, after, changes, review, searchable };
}

function readReceipt(text) {
  let document;
  try {
    document = JSON.parse(text.replace(/^\uFEFF/u, ""));
  } catch {
    throw new Error("This file is not valid JSON.");
  }
  const snapshots = document?.sources?.snapshots;
  const isPairs = document?.format === PAIRS_FORMAT;
  if ((!isPairs && document?.format !== REPORT_FORMAT) || document.sources?.provider !== "HGNC" ||
      document.sources.taxonomyId !== 9606 || !Array.isArray(snapshots) ||
      snapshots.length !== 2 || !Array.isArray(document.rows)) {
    throw new Error("Expected an HGNC Release Audit report-v1 or pairs-v1 receipt.");
  }
  const beforeDate = requiredText(document.comparison?.baseline);
  const afterDate = requiredText(document.comparison?.candidate);
  const releases = [beforeDate, afterDate].map((date) => snapshots.find((snapshot) => snapshot?.date === date));
  if (releases.some((release) => !release) || beforeDate === afterDate) {
    throw new Error("The report needs two distinct releases with matching source records.");
  }
  const rows = document.rows.map(isPairs ? readPairRow : readAuditRow);
  const summary = document.summary;
  const changed = rows.filter((row) => row.changes.length).length;
  if (summary?.rows !== rows.length || (!isPairs && summary.changed !== changed) ||
      summary.needs_attention !== rows.filter((row) => row.review).length) {
    throw new Error("The report totals do not match its row records.");
  }
  const groupImpact = isPairs ? null : readGroupImpact(document.group_impact, rows);
  const releaseLabels = isPairs ? ["Baseline", "Candidate"] : ["Earlier", "Later"];
  const files = releases.flatMap((release, index) => {
    const prefix = releaseLabels[index];
    return ["approved", "withdrawn"].flatMap((name) => {
      const source = release[name];
      return [
        [`${prefix} ${name} file`, source?.file],
        [`${prefix} ${name} SHA-256`, source?.sha256],
      ];
    });
  }).filter(([, value]) => typeof value === "string" && value);
  return {
    isPairs, releaseLabels, before: beforeDate, after: afterDate, rows, groupImpact,
    summary: { rows: summary.rows, changed, needs_attention: summary.needs_attention },
    provenance: [
      ["Source manifest SHA-256", requiredText(document.source_manifest_sha256)],
      isPairs ? ["Pair table SHA-256", requiredText(document.pairs_sha256)] :
        ["Results table SHA-256", requiredText(document.results_sha256)],
      ...(groupImpact ? [["Membership table SHA-256", groupImpact.sha256]] : []),
      ...files,
    ],
  };
}

function stateClass(state) {
  if (state === "unique") return "";
  if (state === "withdrawn" || state === "merged_or_split") return "alert";
  if (state === "ambiguous") return "review";
  return "neutral";
}

function makeCell(label, className) {
  const cell = create("td", "", className);
  cell.setAttribute("role", "cell");
  const mobileLabel = create("span", label, "cell-label");
  mobileLabel.setAttribute("aria-hidden", "true");
  cell.append(mobileLabel);
  return cell;
}

function annotationRecord({ id, symbol, status }) {
  const item = create("div", "", "match");
  item.append(create("strong", symbol));
  const detail = create("p", "", "match-detail");
  detail.append(create("span", id, "accession"), document.createTextNode(` · ${status}`));
  item.append(detail);
  return item;
}

function appendRecords(cell, result) {
  if (result.matches.length) {
    const list = create("ul");
    for (const candidate of result.matches) {
      const item = create("li", "", "match");
      const detail = create("p", "", "match-detail");
      const evidence = candidate.matchedBy.map((basis) => Object.hasOwn(matchLabels, basis) ? matchLabels[basis] : basis).join(", ");
      detail.append(create("span", candidate.id, "accession"));
      if (evidence) detail.append(document.createTextNode(` · ${evidence}`));
      item.append(create("strong", candidate.symbol), detail);
      list.append(item);
    }
    cell.append(list);
  }
  if (result.withdrawal) {
    cell.append(annotationRecord(result.withdrawal));
    const candidates = result.withdrawal.replacements;
    if (candidates.length) {
      cell.append(create("p", "Reported replacement candidates", "candidate-label"));
      const list = create("ul");
      for (const candidate of candidates) {
        const item = create("li", "", "match");
        item.append(annotationRecord(candidate));
        list.append(item);
      }
      cell.append(list);
    }
  }
}

function renderResolution(label, result) {
  const cell = makeCell(label);
  cell.append(create("span", stateLabels[result.state], `pill state ${stateClass(result.state)}`));
  appendRecords(cell, result);
  return cell;
}

function renderPairFinding(label, result) {
  const cell = makeCell(label);
  const { label: status, tone } = pairStates[result.state];
  cell.append(create("span", status, `pill state pair-status ${tone}`));
  for (const [heading, finding] of [["Symbol candidates", result.symbol], ["Supplied accession", result.accession]]) {
    cell.append(create("p", heading, "candidate-label pair-evidence-label"));
    if (!finding.matches.length) cell.append(create("p", stateLabels[finding.state], "match-detail"));
    appendRecords(cell, finding);
  }
  return cell;
}

function renderRow(row) {
  const tr = create("tr");
  tr.setAttribute("role", "row");
  const input = makeCell("Input row", "row-id");
  input.append(create("div", row.identifier, "key"));
  if (active.isPairs) {
    input.append(create("span", row.accession, "accession pair-id"), create("p", `Row ${row.rowId} · line ${row.line}`, "row-meta"));
  } else {
    const kindLabel = Object.hasOwn(kindLabels, row.kind) ? kindLabels[row.kind] : row.kind;
    input.append(create("p", `Row ${row.rowId} · ${kindLabel} · line ${row.line}`, "row-meta"));
  }
  if (row.weight) input.append(create("p", `Weight · ${row.weight}`, "row-meta"));
  const change = makeCell("Change", "change");
  const outcomes = row.changes.map((value) => create("span", labelChange(value), "pill"));
  if (row.review) outcomes.push(create("span", "Needs review", "pill review"));
  if (!outcomes.length) outcomes.push(create("span", "No change", "pill neutral"));
  const indicators = create("div", "", "indicators");
  indicators.append(...outcomes);
  change.append(indicators);
  const renderFinding = active.isPairs ? renderPairFinding : renderResolution;
  const [before, after] = active.releaseLabels.map((label) => `${label} release`);
  tr.append(input, renderFinding(before, row.before), renderFinding(after, row.after), change);
  return tr;
}

function renderRows() {
  if (!active) return;
  const filter = el("row-filter").value;
  const search = el("row-search").value.trim().toLowerCase();
  const filtered = active.rows.filter((row) =>
    (filter === "all" || (filter === "changed" ? row.changes.length > 0 : row.review)) &&
    (!search || row.searchable.some((field) => field.includes(search))));
  const start = pageIndex * PAGE_SIZE;
  const current = filtered.slice(start, start + PAGE_SIZE);
  el("report-rows").replaceChildren(...current.map(renderRow));
  el("no-rows").hidden = filtered.length > 0;
  el("row-range").textContent = filtered.length
    ? `Showing ${formatCount.format(start + 1)}–${formatCount.format(start + current.length)} of ${formatCount.format(filtered.length)} rows`
    : "0 matching rows";
  el("prev-page").disabled = pageIndex === 0;
  el("next-page").disabled = start + PAGE_SIZE >= filtered.length;
}

function renderGroup() {
  const impact = active?.groupImpact;
  if (!impact) return;
  const group = impact.groups[Number(el("group-select").value)];
  const result = el("group-result");
  const evidence = el("group-evidence");
  evidence.replaceChildren();
  el("group-lines").hidden = !group;
  if (!group) {
    result.replaceChildren(create("p", "The receipt contains no group records.", "group-id"));
    return;
  }

  const metrics = create("dl", "", "group-metrics");
  for (const [date, side] of [[active.before, group.before], [active.after, group.after]]) {
    const metric = create("div");
    const count = create("dd");
    count.append(create("strong", formatCount.format(side.rows.length)),
      document.createTextNode(side.rows.length === 1 ? " joined row" : " joined rows"));
    if (impact.weightProvided) {
      const weight = side.weight === null ? "Unavailable · missing weights" : `Exact weight sum · ${side.weight}`;
      count.append(create("span", weight));
    }
    metric.append(create("dt", date), count);
    metrics.append(metric);
  }
  result.replaceChildren(create("h4", group.id, "group-id"), metrics);

  const items = [
    ["Earlier release lines", group.before.rows],
    ["Later release lines", group.after.rows],
    ["Added lines", group.added],
    ["Removed lines", group.removed],
  ];
  if (group.before.missing.length) items.push(["Earlier missing weights", group.before.missing]);
  if (group.after.missing.length) items.push(["Later missing weights", group.after.missing]);
  for (const [label, lines] of items) {
    evidence.append(create("dt", label), create("dd", lines.length ? lines.join(", ") : "None"));
  }
}

function showGroups(impact) {
  el("group-impact").hidden = !impact;
  el("group-lines").open = false;
  const picker = el("group-select");
  picker.replaceChildren();
  if (!impact) {
    el("group-result").replaceChildren();
    el("group-evidence").replaceChildren();
    return;
  }
  el("group-picker").hidden = impact.groups.length < 2;
  const policy = impact.includePreviousSymbols
    ? "Stable accessions and unique approved symbols, plus opted-in unique previous symbols."
    : "Stable accessions and unique approved symbols.";
  const unit = impact.membershipCount === 1 ? "entry" : "entries";
  el("group-policy").textContent = `${formatCount.format(impact.membershipCount)} membership ${unit}. ${policy}`;
  const options = document.createDocumentFragment();
  for (const [index, group] of impact.groups.entries()) {
    const option = create("option", group.id);
    option.value = String(index);
    options.append(option);
  }
  picker.append(options);
  renderGroup();
}

function showReceipt(receipt, source, selectedExample) {
  active = receipt;
  for (const [name, example] of Object.entries(examples)) {
    el(example.button).setAttribute("aria-pressed", String(name === selectedExample));
  }
  el("report-source").textContent = source;
  for (const [index, side] of ["before", "after"].entries()) {
    const label = `${receipt.releaseLabels[index]} release`;
    el(`label-${side}`).textContent = label;
    el(`column-${side}`).textContent = label;
  }
  el("release-before").textContent = receipt.before;
  el("release-after").textContent = receipt.after;
  el("total-rows").textContent = formatCount.format(receipt.summary.rows);
  el("changed-rows").textContent = formatCount.format(receipt.summary.changed);
  el("changed-label").textContent = receipt.isPairs ? "Pairs with status changes" : "Rows with changes";
  el("changed-option").textContent = receipt.isPairs ? "Pair status changed" : "Changed rows";
  el("review-option").textContent = `Rows needing review (${formatCount.format(receipt.summary.needs_attention)})`;
  el("provenance-fields").replaceChildren(...receipt.provenance.flatMap(([label, value]) => [
    create("dt", label), create("dd", value),
  ]));
  el("provenance").hidden = receipt.provenance.length === 0;
  el("provenance").open = false;
  showGroups(receipt.groupImpact);
  el("row-filter").value = "all";
  el("row-search").value = "";
  el("row-search").placeholder = receipt.isPairs ? "e.g. HGNC:15822" : "e.g. HGNC:16021";
  pageIndex = 0;
  el("report").hidden = false;
  el("empty").hidden = true;
  renderRows();
}

function showNotice(message, error = false) {
  const notice = el("notice");
  notice.textContent = message;
  notice.toggleAttribute("data-error", error);
}

el("open-local").addEventListener("click", () => el("local-receipt").click());
el("local-receipt").addEventListener("change", async (event) => {
  const picker = event.currentTarget;
  const [file] = picker.files;
  picker.value = "";
  if (!file) return;
  const request = ++loadVersion;
  showNotice("");
  try {
    if (file.size > MAX_BYTES) throw new Error(`Choose a JSON receipt up to ${MAX_MIB} MiB.`);
    const receipt = readReceipt(await file.text());
    if (request !== loadVersion) return;
    showReceipt(receipt, `Local receipt · ${file.name}`);
  } catch (error) {
    if (request === loadVersion) showNotice(error.message, true);
  }
});

async function loadExample(name, initial = false) {
  const request = ++loadVersion;
  const example = examples[name];
  showNotice("");
  try {
    const response = await fetch(`./examples/${example.file}`, { credentials: "omit" });
    if (!response.ok) throw new Error("Example receipt unavailable.");
    const receipt = readReceipt(await response.text());
    if (request === loadVersion) showReceipt(receipt, example.label, name);
  } catch {
    if (request === loadVersion && !initial) {
      showNotice("The example could not be loaded. Open a local receipt to continue.", true);
    }
  }
}

for (const [name, example] of Object.entries(examples)) {
  el(example.button).addEventListener("click", () => loadExample(name));
}
el("group-select").addEventListener("change", renderGroup);
el("row-filter").addEventListener("change", () => { pageIndex = 0; renderRows(); });
el("row-search").addEventListener("input", () => { pageIndex = 0; renderRows(); });
el("prev-page").addEventListener("click", () => { pageIndex -= 1; renderRows(); });
el("next-page").addEventListener("click", () => { pageIndex += 1; renderRows(); });

if (location.protocol === "https:" || location.protocol === "http:") loadExample("audit", true);
