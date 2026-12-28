/* Inverted-duty refund: the interface. All arithmetic is done by the local
   server; this file only shows what it returns. DOM is built with
   textContent, never innerHTML, so typed text cannot become markup. */
(function () {
  "use strict";
  var $ = function (s, r) { return (r || document).querySelector(s); };
  var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
  var state = { claims: [], current: null, view: null, settings: null, editing: { inward: -1, outward: -1 }, supersedes: "" };

  function h(tag, attrs) {
    var el = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      if (k === "text") el.textContent = attrs[k];
      else if (k === "cls") el.className = attrs[k];
      else el.setAttribute(k, attrs[k]);
    });
    for (var i = 2; i < arguments.length; i++) {
      var c = arguments[i];
      if (c == null) continue;
      el.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    }
    return el;
  }

  // Paise to rupees with Indian grouping; integers only, no float arithmetic on money.
  function rs(p) {
    p = Number(p) || 0;
    var neg = p < 0; if (neg) p = -p;
    var whole = Math.floor(p / 100), frac = p % 100;
    var d = String(whole), out = d.length <= 3 ? d : d.slice(-3);
    if (d.length > 3) { var rest = d.slice(0, -3); while (rest.length > 2) { out = rest.slice(-2) + "," + out; rest = rest.slice(0, -2); } out = rest + "," + out; }
    return (neg ? "-" : "") + "₹" + out + "." + (frac < 10 ? "0" : "") + frac;
  }
  function plain(p) { p = Number(p) || 0; if (!p) return ""; var neg = p < 0; if (neg) p = -p; var f = p % 100; return (neg ? "-" : "") + Math.floor(p / 100) + "." + (f < 10 ? "0" : "") + f; }
  function rate(bp) { return (bp / 100) + "%"; }

  function flash(msg, level) {
    var f = $("#flash");
    f.textContent = msg; f.dataset.level = level || ""; f.hidden = !msg;
    if (msg && level === "bad") f.scrollIntoView({ block: "nearest" });
  }

  function api(method, url, body, raw) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) {
      opt.body = raw ? body : JSON.stringify(body);
      opt.headers["Content-Type"] = raw ? "text/csv" : "application/json";
    }
    return fetch(url, opt).then(function (r) {
      return r.json().then(function (j) {
        if (!r.ok) throw new Error(j.error || ("the server answered " + r.status));
        return j;
      });
    });
  }
  function fail(e) { flash(e.message, "bad"); }

  // ---------- tabs ----------
  $$("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () {
      $$("[data-tab]").forEach(function (x) { x.setAttribute("aria-pressed", x === b ? "true" : "false"); });
      $$(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + b.dataset.tab; });
      if (b.dataset.tab === "tracker") loadTracker();
    });
  });

  // ---------- loading ----------
  function loadState(selectId) {
    return api("GET", "/api/state").then(function (s) {
      state.claims = s.claims; state.settings = s.settings;
      $("#data-file").textContent = s.dataFile;
      var sel = $("#claim");
      sel.textContent = "";
      if (!s.claims.length) sel.appendChild(h("option", { value: "", text: "No claims yet" }));
      s.claims.forEach(function (c) {
        var label = c.label + " · " + c.period + (c.filed ? " · filed" : c.draft ? " · draft" : "");
        sel.appendChild(h("option", { value: c.id, text: label }));
      });
      var id = selectId || state.current || (s.claims[0] && s.claims[0].id) || "";
      if (!s.claims.some(function (c) { return c.id === id; })) id = s.claims[0] ? s.claims[0].id : "";
      sel.value = id;
      fillSettings();
      return id ? loadClaim(id) : showClaim(null);
    }).catch(fail);
  }
  function loadClaim(id) {
    return api("GET", "/api/claim?id=" + encodeURIComponent(id)).then(showClaim).catch(fail);
  }

  function showClaim(v) {
    state.view = v; state.current = v ? v.claim.id : null;
    $$("[data-needs-claim]").forEach(function (e) { e.hidden = !v; });
    $$("[data-empty]").forEach(function (e) { e.hidden = !!v; });
    $("#copy-claim").disabled = !v; $("#delete-claim").disabled = !v || v.locked;
    $("#lockline").hidden = !(v && v.locked);
    $$("#claim-form input, #claim-form select, #claim-form button, .lineform input, .lineform select, .lineform button, .importform input, .importform button")
      .forEach(function (e) { e.disabled = !!(v && v.locked); });
    if (!v) { renderFiling(); return; }
    fillClaimForm(v.claim, v.result);
    renderInward(v); renderOutward(v); renderResult(v); renderPack(v); renderFiling();
  }

  // ---------- claim form ----------
  function fillClaimForm(c, res) {
    var f = $("#claim-form");
    var set = function (n, val) { var e = f.elements[n]; if (e) e.value = val || ""; };
    set("Label", c.label); set("PeriodFrom", c.periodFrom); set("PeriodTo", c.periodTo); set("FilingDate", c.filingDate);
    set("Basis", c.basis); set("ReturnDueDate", c.returnDueDate);
    set("ATTNonZero", plain(c.attNonZero)); set("ATTZeroGoods", plain(c.attZeroGoods)); set("ATTZeroServices", plain(c.attZeroServices));
    ["igst", "cgst", "sgst"].forEach(function (k) {
      set("LedgerEnd." + k.toUpperCase(), plain(c.ledgerEnd[k])); set("LedgerAtFiling." + k.toUpperCase(), plain(c.ledgerAtFiling[k]));
    });
    ["notExcluded", "notSameGoods", "returnsFiled"].forEach(function (k) { f.elements["Confirm." + k].checked = !!c.confirm[k]; });
    $("#basis-field").hidden = !(res && res.unsettled) && !c.basis;
  }
  $("#claim-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!state.current) return;
    var f = ev.target, v = function (n) { return f.elements[n].value; };
    var body = {
      Label: v("Label"), PeriodFrom: v("PeriodFrom"), PeriodTo: v("PeriodTo"), FilingDate: v("FilingDate"), Basis: v("Basis"), ReturnDueDate: v("ReturnDueDate"),
      ATTNonZero: v("ATTNonZero"), ATTZeroGoods: v("ATTZeroGoods"), ATTZeroServices: v("ATTZeroServices"),
      LedgerEnd: { IGST: v("LedgerEnd.IGST"), CGST: v("LedgerEnd.CGST"), SGST: v("LedgerEnd.SGST") },
      LedgerAtFiling: { IGST: v("LedgerAtFiling.IGST"), CGST: v("LedgerAtFiling.CGST"), SGST: v("LedgerAtFiling.SGST") },
      Confirm: { notExcluded: f.elements["Confirm.notExcluded"].checked, notSameGoods: f.elements["Confirm.notSameGoods"].checked, returnsFiled: f.elements["Confirm.returnsFiled"].checked }
    };
    api("PUT", "/api/claim?id=" + encodeURIComponent(state.current), body).then(function (r) {
      showClaim(r); flash("Claim saved. " + (r.result.errors.length ? r.result.errors.length + " problem(s) to fix: see Refund working." : ""), r.result.errors.length ? "" : "ok");
      return loadState(state.current);
    }).catch(fail);
  });

  $("#claim").addEventListener("change", function (e) { flash(""); if (e.target.value) loadClaim(e.target.value); });
  $("#new-claim").addEventListener("click", function () {
    api("POST", "/api/claim", { Label: "" }).then(function (r) { flash("New claim started. Fill in the period and figures.", "ok"); return loadState(r.claim.id); }).catch(fail);
  });
  $("#copy-claim").addEventListener("click", function () {
    if (!state.current) return;
    api("POST", "/api/claim/copy?id=" + encodeURIComponent(state.current)).then(function (r) { flash("Copied to a new draft. Set its filing date.", "ok"); return loadState(r.claim.id); }).catch(fail);
  });
  $("#delete-claim").addEventListener("click", function () {
    if (!state.current || !window.confirm("Delete this draft and all its lines? This cannot be undone.")) return;
    api("DELETE", "/api/claim?id=" + encodeURIComponent(state.current)).then(function () { state.current = null; flash("Draft deleted.", "ok"); return loadState(); }).catch(fail);
  });

  // ---------- lines ----------
  function cell(label, content, cls) {
    var td = h("td", { "data-label": label });
    if (cls) td.className = cls;
    if (typeof content === "string") td.textContent = content; else if (content) td.appendChild(content);
    return td;
  }
  function headRow(table, labels) {
    var tr = h("tr"); labels.forEach(function (l) { tr.appendChild(h("th", { text: l })); });
    table.appendChild(h("thead", null, tr));
  }
  function actions(kind, i) {
    var span = h("span");
    var ed = h("button", { type: "button", text: "Edit", "data-edit": kind, "data-i": String(i) });
    var del = h("button", { type: "button", text: "Remove", "data-del": kind, "data-i": String(i) });
    if (state.view && state.view.locked) { ed.disabled = true; del.disabled = true; }
    span.appendChild(ed); span.appendChild(del);
    return span;
  }

  function renderInward(v) {
    var t = $("#inward-table"); t.textContent = "";
    var lines = v.claim.inward;
    if (!lines.length) { t.appendChild(h("tbody", null, h("tr", null, cell("", "No inward lines yet.")))); return; }
    headRow(t, ["#", "Document", "Category", "Taxable", "Tax", "Credit taken", "Counted (2026 formula)", "Counted (2022 formula)", ""]);
    var body = h("tbody");
    lines.forEach(function (l, i) {
      var lc = v.result.lines[i] || {};
      var tax = (l.tax.igst || 0) + (l.tax.cgst || 0) + (l.tax.sgst || 0);
      var sum = function (x) { return x ? (x.igst + x.cgst + x.sgst) : 0; };
      var withWhy = function (amt, why) { var s = h("span", null, rs(amt)); s.appendChild(h("span", { cls: "why", text: why || "" })); return s; };
      var tr = h("tr");
      tr.appendChild(cell("#", String(i + 1)));
      tr.appendChild(cell("Document", (l.docType === "credit-note" ? "Credit note " : l.docType === "bill-of-entry" ? "Bill of entry " : "") + l.docNo + " · " + l.docDate + (l.supplierName ? " · " + l.supplierName : "")));
      tr.appendChild(cell("Category", l.category + (l.blocked ? " · blocked 17(5)" : "")));
      tr.appendChild(cell("Taxable", rs(l.taxable), "num"));
      tr.appendChild(cell("Tax", rs(tax) + " at " + rate(l.rate), "num"));
      tr.appendChild(cell("Credit taken", l.availedPeriod + (l.availedOn ? " (on " + l.availedOn + ")" : "")));
      tr.appendChild(cell("Counted (2026)", withWhy(sum(lc.new), lc.newWhy)));
      tr.appendChild(cell("Counted (2022)", withWhy(sum(lc.old), lc.oldWhy)));
      tr.appendChild(cell("", actions("inward", i), "acts"));
      body.appendChild(tr);
    });
    t.appendChild(body);
  }

  function renderOutward(v) {
    var t = $("#outward-table"); t.textContent = "";
    var lines = v.claim.outward;
    if (!lines.length) { t.appendChild(h("tbody", null, h("tr", null, cell("", "No outward lines yet.")))); return; }
    headRow(t, ["#", "Document", "HSN", "Taxable", "Rate", "IGST", "CGST", "SGST", ""]);
    var body = h("tbody");
    lines.forEach(function (l, i) {
      var tx = v.outwardTax[i] || { igst: 0, cgst: 0, sgst: 0 };
      var tr = h("tr");
      tr.appendChild(cell("#", String(i + 1)));
      tr.appendChild(cell("Document", (l.docType === "credit-note" ? "Credit note " : "") + l.docNo + " · " + l.docDate + (l.interState ? " · inter-State" : "")));
      tr.appendChild(cell("HSN", l.hsn || "-"));
      tr.appendChild(cell("Taxable", rs(l.taxable), "num"));
      tr.appendChild(cell("Rate", rate(l.rate) + (l.rateNotification ? " (" + l.rateNotification + ")" : "")));
      tr.appendChild(cell("IGST", rs(tx.igst), "num"));
      tr.appendChild(cell("CGST", rs(tx.cgst), "num"));
      tr.appendChild(cell("SGST", rs(tx.sgst), "num"));
      tr.appendChild(cell("", actions("outward", i), "acts"));
      body.appendChild(tr);
    });
    t.appendChild(body);
  }

  function lineToForm(kind, l) {
    var f = $("#" + kind + "-form"), set = function (n, val) { if (f.elements[n]) f.elements[n].value = val == null ? "" : val; };
    set("DocType", l.docType); set("DocNo", l.docNo); set("DocDate", l.docDate); set("HSN", l.hsn); set("Taxable", plain(l.taxable));
    set("Rate", String(l.rate / 100)); set("RateNotification", l.rateNotification);
    if (kind === "inward") {
      set("Category", l.category); set("SupplierGSTIN", l.supplierGstin); set("SupplierName", l.supplierName); set("PortCode", l.portCode);
      set("IGST", plain(l.tax.igst)); set("CGST", plain(l.tax.cgst)); set("SGST", plain(l.tax.sgst));
      set("AvailedPeriod", l.availedPeriod); set("AvailedOn", l.availedOn); set("GSTR2BPeriod", l.gstr2bPeriod);
      set("RevIGST", plain(l.reversal.igst)); set("RevCGST", plain(l.reversal.cgst)); set("RevSGST", plain(l.reversal.sgst));
      f.elements.Blocked.checked = !!l.blocked;
    } else {
      f.elements.InterState.checked = !!l.interState;
    }
  }

  document.addEventListener("click", function (e) {
    var b = e.target.closest("button"); if (!b) return;
    if (b.dataset.edit) {
      var kind = b.dataset.edit, i = Number(b.dataset.i);
      state.editing[kind] = i;
      lineToForm(kind, state.view.claim[kind][i]);
      $("#" + kind + "-form-title").textContent = "Edit " + kind + " line " + (i + 1);
      $("#" + kind + "-form").scrollIntoView({ block: "start" });
    } else if (b.dataset.del) {
      if (!window.confirm("Remove this line from the draft?")) return;
      api("DELETE", "/api/line?id=" + encodeURIComponent(state.current) + "&kind=" + b.dataset.del + "&i=" + b.dataset.i)
        .then(function (r) { showClaim(r); flash("Line removed.", "ok"); }).catch(fail);
    } else if (b.dataset.correct || b.dataset.cancel) {
      prepareCorrection(b.dataset.correct || b.dataset.cancel, !!b.dataset.cancel, b.dataset.claim);
    }
  });

  ["inward", "outward"].forEach(function (kind) {
    var f = $("#" + kind + "-form");
    f.addEventListener("reset", function () { state.editing[kind] = -1; $("#" + kind + "-form-title").textContent = "Add an " + kind + " line"; });
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      if (!state.current) return;
      var data = {};
      $$("input, select", f).forEach(function (e) { if (e.name) data[e.name] = e.type === "checkbox" ? (e.checked ? "yes" : "no") : e.value; });
      var body = { Kind: kind, Index: state.editing[kind] };
      body[kind === "inward" ? "Inward" : "Outward"] = data;
      api("POST", "/api/line?id=" + encodeURIComponent(state.current), body).then(function (r) {
        showClaim(r); f.reset(); flash("Line saved.", "ok");
      }).catch(fail);
    });
  });

  $$(".importform").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var file = $("input[type=file]", f).files[0];
      if (!file || !state.current) { flash("Choose a CSV file first.", "bad"); return; }
      file.text().then(function (txt) {
        return api("POST", "/api/import?id=" + encodeURIComponent(state.current) + "&kind=" + f.dataset.kind, txt, true);
      }).then(function (r) { showClaim(r); f.reset(); flash("Imported.", "ok"); }).catch(fail);
    });
  });

  // ---------- result ----------
  function issues(list) {
    var ul = h("ul", { cls: "issues" });
    list.forEach(function (i) {
      var li = h("li", { cls: i.level });
      if (i.where) li.appendChild(h("span", { cls: "where", text: i.where }));
      li.appendChild(h("span", { cls: "lvl", text: (i.level === "error" ? "Fix: " : i.level === "warn" ? "Read: " : "Note: ") }));
      li.appendChild(document.createTextNode(i.text));
      if (i.source) { li.appendChild(document.createTextNode(" ")); li.appendChild(h("a", { href: i.source, text: "source" })); }
      ul.appendChild(li);
    });
    return ul;
  }
  function draftBox(res) {
    if (!res.draft) return null;
    var box = h("div", { cls: "draft" }, h("div", { cls: "big", text: "DRAFT" }), h("div", { text: "Not ready to file until:" }));
    var ul = h("ul"); res.draftReasons.forEach(function (r) { ul.appendChild(h("li", { text: r })); });
    box.appendChild(ul);
    return box;
  }
  function working(w, chosen) {
    if (!w) return null;
    var d = h("div", { cls: "working" + (chosen ? " chosen" : "") });
    d.appendChild(h("h3", { text: w.title }));
    d.appendChild(h("span", { cls: "tag2" + (chosen ? " on" : ""), text: chosen ? "applies to this claim" : "for comparison" }));
    d.appendChild(h("p", { cls: "formula", text: w.text }));
    var ol = h("ol"); w.steps.forEach(function (s) { ol.appendChild(h("li", { text: s })); });
    d.appendChild(ol);
    d.appendChild(h("div", { cls: "max", text: rs(w.max) }));
    d.appendChild(h("a", { href: w.source, text: "source of the formula" }));
    return d;
  }

  function renderResult(v) {
    var res = v.result, box = $("#result"); box.textContent = "";
    var db = draftBox(res); if (db) box.appendChild(db);
    var chosen = res.applies;
    var head = h("div", { cls: "result-primary" });
    head.appendChild(h("div", { cls: "k", text: "Refund you can claim" }));
    if (chosen) {
      head.appendChild(h("div", { cls: "v", text: rs(res.claimable) }));
      head.appendChild(h("div", { cls: "sub", text: "Limited by " + res.limitedBy + ". Maximum refund under the formula: " + rs(res.maxRefund) + ". Rounded down to the paisa." }));
      head.appendChild(h("div", { cls: "sub", text: "Debit from the credit ledger (rule 89(3)): IGST " + rs(res.debit.igst) + " · CGST " + rs(res.debit.cgst) + " · SGST/UTGST " + rs(res.debit.sgst) }));
    } else {
      head.appendChild(h("div", { cls: "v", text: "No amount yet" }));
      head.appendChild(h("div", { cls: "sub", text: res.unsettled ? "Which rule 89(5) applies to this claim is not settled. Choose a reading on the Claim tab; both results are below." : "Fix the problems below first." }));
    }
    box.appendChild(head);
    if (res.errors.length) { box.appendChild(h("h3", { cls: "sub", text: "Problems to fix (" + res.errors.length + ")" })); box.appendChild(issues(res.errors)); }
    if (res.warnings.length) { box.appendChild(h("h3", { cls: "sub", text: "Read before filing (" + res.warnings.length + ")" })); box.appendChild(issues(res.warnings)); }
    if (res.old || res.new) {
      box.appendChild(h("h3", { cls: "sub", text: "The formula, worked through" }));
      var g = h("div", { cls: "workings" });
      [working(res.new, chosen === "2026"), working(res.old, chosen === "2022")].forEach(function (x) { if (x) g.appendChild(x); });
      box.appendChild(g);
    }
    if (res.timeLimit) box.appendChild(h("p", { cls: "note", text: "Time limit (section 54(1), " + state.settings.timeLimitYears + " years from the relevant date, check current rules): file by " + res.timeLimit + "." }));
    if (v.laterFiled.length) box.appendChild(issues([{ level: "warn", text: "A claim for a later period is already filed (ARN " + v.laterFiled.join(", ") + "). An earlier period cannot be filed after a later one in the same category, except a fresh application after a deficiency memo (Circular 125/44/2019-GST, para 8)." }]));
  }

  // ---------- pack ----------
  function table(headings, rows, cls) {
    var t = h("table", { cls: "breakdown stack " + (cls || "") });
    headRow(t, headings);
    var b = h("tbody");
    rows.forEach(function (r) { var tr = h("tr"); r.forEach(function (c, i) { tr.appendChild(cell(headings[i], c)); }); b.appendChild(tr); });
    t.appendChild(b);
    return h("div", { cls: "tablewrap", tabindex: "0", role: "region", "aria-label": headings[0] + " table" }, t);
  }
  function renderPack(v) {
    var res = v.result, box = $("#pack"); box.textContent = "";
    var db = draftBox(res); if (db) box.appendChild(db);
    if (v.workedUnder) box.appendChild(h("p", { cls: "note", text: v.workedUnder }));
    box.appendChild(h("p", { cls: "note", text: v.layoutNote + " Form: " + (res.form || "-") + "." }));
    var id = encodeURIComponent(v.claim.id);
    var row = h("div", { cls: "btnrow noprint" });
    if (res.applies) row.appendChild(h("a", { cls: "btn ghost", href: "/api/statement1.csv?id=" + id, text: "Download Statement 1 (CSV)" }));
    row.appendChild(h("a", { cls: "btn ghost", href: "/api/statement1a.csv?id=" + id, text: "Download Statement 1A (CSV)" }));
    var pr = h("button", { cls: "btn primary", type: "button", text: "Print the pack" }); pr.addEventListener("click", function () { window.print(); });
    row.appendChild(pr);
    box.appendChild(row);
    box.appendChild(h("h3", { cls: "sub", text: "Statement 1 [rule 89(5)]: calculation of refund amount" }));
    if (v.statement1 && v.statement1.length) {
      var rows = v.statement1.map(function (r) {
        var t = r.isTotal;
        return [r.head, t ? rs(r.turnover) : "", rs(r.taxPayable), t ? rs(r.attNonZero) : "", t ? rs(r.attZeroG) : "", t ? rs(r.attZeroS) : "", rs(r.netItc), rs(r.itcInSvc), t ? rs(r.maxRefund) : ""];
      });
      box.appendChild(table(v.s1Headings, rows, "wide"));
      box.appendChild(h("p", { cls: "hint", text: "Column 5 is worked on the consolidated amounts, as the portal does, so it is shown on the TOTAL row only. How the portal fills it head by head was not checked. The refund by head is the rule 89(3) debit: IGST " + rs(res.debit.igst) + ", CGST " + rs(res.debit.cgst) + ", SGST/UTGST " + rs(res.debit.sgst) + "." }));
    } else {
      box.appendChild(h("p", { cls: "empty", text: "No Statement 1 until a formula applies (see Refund working)." }));
    }
    box.appendChild(h("h3", { cls: "sub", text: "Statement 1A [rule 89(2)(h)]: inward supplies received" }));
    box.appendChild(v.inward1A.length ? table(v.inHeadings, v.inward1A, "wide") : h("p", { cls: "empty", text: "No inward lines." }));
    box.appendChild(h("h3", { cls: "sub", text: "Statement 1A: outward supplies issued" }));
    box.appendChild(v.outward1A.length ? table(v.outHeadings, v.outward1A, "wide") : h("p", { cls: "empty", text: "No outward lines." }));
    box.appendChild(h("h3", { cls: "sub", text: "Also needed with the application (not produced here)" }));
    var ul = h("ul", { cls: "links" });
    ["Annexure 3: item-wise statement of inward supplies.", "Declaration A (eligibility of input tax credit), Declaration E (non-prosecution) and Undertaking B, as the form lists for an inverted-duty claim.",
      "Statement 1A must agree with GSTR-1 (as amended by GSTR-1A); column 3 of Statement 1 with GSTR-3B Table 3.1."].forEach(function (t) { ul.appendChild(h("li", { text: t })); });
    box.appendChild(ul);
  }

  // ---------- tracker ----------
  function headsFields(prefix, label) {
    var d = h("div", { cls: "row3" });
    ["IGST", "CGST", "SGST"].forEach(function (k) {
      var id = prefix + "-" + k.toLowerCase();
      d.appendChild(h("div", { cls: "field" }, h("label", { "for": id, text: label + " " + (k === "SGST" ? "SGST/UTGST" : k) }), h("input", { type: "text", inputmode: "decimal", id: id, name: prefix + "." + k })));
    });
    return d;
  }
  function renderFiling() {
    var box = $("#filing"); box.textContent = "";
    var v = state.view;
    if (!v) { box.appendChild(h("p", { cls: "empty", text: "No claim selected." })); return; }
    var f = h("form", { id: "event-form", cls: "claimcard" });
    if (!v.locked) {
      f.appendChild(h("h3", { text: "Record " + v.claim.label + " as filed" }));
      f.appendChild(h("p", { cls: "hint", text: v.result.draft ? "The pack is a DRAFT: it cannot be recorded as filed until the points on the Refund working tab are settled." : "Claimable " + rs(v.result.claimable) + ". Leave the amounts blank to record the split worked out: IGST " + rs(v.result.debit.igst) + ", CGST " + rs(v.result.debit.cgst) + ", SGST " + rs(v.result.debit.sgst) + "." }));
      f.appendChild(h("input", { type: "hidden", name: "Kind", value: "filed" }));
    } else {
      f.appendChild(h("h3", { id: "event-title", text: "Add an entry to " + v.claim.label }));
      var sel = h("select", { id: "e-kind", name: "Kind" });
      [["acknowledged", "Acknowledged (RFD-02)"], ["deficiency", "Deficiency memo (RFD-03)"], ["provisional", "Provisional order (RFD-04)"], ["final", "Final order (RFD-06)"], ["paid", "Refund received in the bank"], ["withdrawn", "Withdrawn"], ["void", "Cancel an entry typed in error"]]
        .forEach(function (o) { sel.appendChild(h("option", { value: o[0], text: o[1] })); });
      f.appendChild(h("div", { cls: "field" }, h("label", { "for": "e-kind", text: "What happened" }), sel));
    }
    var grid = h("div", { cls: "row3" });
    grid.appendChild(h("div", { cls: "field" }, h("label", { "for": "e-date", text: v.locked ? "Date on the order or receipt" : "Date filed" }), h("input", { type: "date", id: "e-date", name: "EventDate" })));
    grid.appendChild(h("div", { cls: "field" }, h("label", { "for": "e-ref", text: v.locked ? "Order or reference number" : "ARN" }), h("input", { type: "text", id: "e-ref", name: "Ref" })));
    f.appendChild(grid);
    f.appendChild(headsFields("Amount", v.locked ? "Amount" : "Claimed"));
    if (v.locked) {
      var rej = headsFields("Rejected", "Rejected");
      rej.id = "rejected-fields";
      f.appendChild(h("p", { cls: "hint", text: "For a final order, Amount is the whole refund it sanctions, including any provisional refund already ordered. Rejected amounts apply to a final order only." }));
      f.appendChild(rej);
    }
    f.appendChild(h("div", { cls: "field" }, h("label", { "for": "e-note", text: "Note (needed for a correction or cancellation)" }), h("input", { type: "text", id: "e-note", name: "Note" })));
    f.appendChild(h("input", { type: "hidden", name: "Supersedes", value: "" }));
    var btns = h("div", { cls: "btnrow" }, h("button", { cls: "btn primary", type: "submit", text: v.locked ? "Add entry" : "Record as filed" }));
    if (v.locked) { var clr = h("button", { cls: "btn ghost", type: "button", text: "Clear correction" }); clr.addEventListener("click", function () { f.elements.Supersedes.value = ""; $("#event-title").textContent = "Add an entry to " + v.claim.label; }); btns.appendChild(clr); }
    f.appendChild(btns);
    if (!v.locked && v.result.draft) $$("input, button", f).forEach(function (e) { e.disabled = true; });
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var el = f.elements, g = function (n) { return el[n] ? el[n].value : ""; };
      var body = { ClaimID: v.claim.id, Kind: g("Kind"), EventDate: g("EventDate"), Ref: g("Ref"), Supersedes: g("Supersedes"), Note: g("Note"),
        Amount: { IGST: g("Amount.IGST"), CGST: g("Amount.CGST"), SGST: g("Amount.SGST") },
        Rejected: { IGST: g("Rejected.IGST"), CGST: g("Rejected.CGST"), SGST: g("Rejected.SGST") } };
      api("POST", "/api/event", body).then(function () { flash("Entry recorded.", "ok"); return loadState(v.claim.id); }).then(loadTracker).catch(fail);
    });
    box.appendChild(f);
  }

  function prepareCorrection(eventId, cancel, claimId) {
    if (!state.view || state.view.claim.id !== claimId) { $("#claim").value = claimId; loadClaim(claimId).then(function () { prepareCorrection(eventId, cancel, claimId); }); return; }
    var f = $("#event-form"); if (!f || !f.elements.Kind) return;
    var ev = (state.view.view.events || []).filter(function (e) { return e.id === eventId; })[0];
    if (!ev) return;
    f.elements.Supersedes.value = eventId;
    f.elements.Kind.value = cancel ? "void" : ev.kind;
    if (!cancel) {
      f.elements.EventDate.value = ev.eventDate; f.elements.Ref.value = ev.ref || "";
      ["IGST", "CGST", "SGST"].forEach(function (k) { f.elements["Amount." + k].value = plain(ev.amount[k.toLowerCase()]); f.elements["Rejected." + k].value = plain(ev.rejected[k.toLowerCase()]); });
    }
    $("#event-title").textContent = (cancel ? "Cancel entry " : "Correct entry ") + eventId + " (" + ev.label + ")";
    f.scrollIntoView({ block: "start" });
  }

  function loadTracker() {
    return api("GET", "/api/tracker").then(function (list) {
      var box = $("#tracker"); box.textContent = "";
      if (!list.length) { box.appendChild(h("p", { cls: "empty", text: "No claim is recorded as filed yet. A claim appears here once you record it as filed above." })); return; }
      list.forEach(function (row) {
        var v = row.view, c = h("div", { cls: "claimcard" });
        c.appendChild(h("h3", { text: row.label + " · ARN " + v.arn + " · filed " + v.filedOn }));
        c.appendChild(h("p", { cls: "status", text: v.status }));
        var st = h("div", { cls: "stats" });
        [["Claimed", v.claimed], ["Provisional", v.provisional], ["Sanctioned (final)", v.sanctioned], ["Rejected", v.rejected], ["Received", v.paid]].forEach(function (x) {
          st.appendChild(h("div", { cls: "c" }, h("div", { cls: "n", text: rs(x[1].igst + x[1].cgst + x[1].sgst) }), h("div", { cls: "l", text: x[0] })));
        });
        st.appendChild(h("div", { cls: "c" }, h("div", { cls: "n", text: rs(v.undecided) }), h("div", { cls: "l", text: "Not yet decided" })));
        st.appendChild(h("div", { cls: "c" }, h("div", { cls: "n", text: rs(v.unpaid) }), h("div", { cls: "l", text: "Sanctioned, not received" })));
        c.appendChild(st);
        c.appendChild(h("p", { cls: "hint", text: "Acknowledgement due by " + v.ackDue + " (rule 90(2)). Final order due by " + v.orderDue + " (section 54(7), " + state.settings.finalOrderDays + " days, check current rules)." }));
        if (v.issues.length) c.appendChild(issues(v.issues.map(function (t) { return { level: "warn", text: t }; })));
        var rows = v.events.map(function (e) {
          var acts = h("span");
          if (!e.supersededBy && e.kind !== "filed" && e.kind !== "void") {
            acts.appendChild(h("button", { type: "button", text: "Correct", "data-correct": e.id, "data-claim": v.claimId }));
            acts.appendChild(h("button", { type: "button", text: "Cancel", "data-cancel": e.id, "data-claim": v.claimId }));
          }
          var amt = e.amount.igst + e.amount.cgst + e.amount.sgst, rej = e.rejected.igst + e.rejected.cgst + e.rejected.sgst;
          return { gone: !!e.supersededBy, cells: [e.id, e.label + (e.correction ? " (corrects " + e.supersedes + ")" : e.kind === "void" ? " (" + e.supersedes + ")" : ""), e.eventDate, e.ref || "-",
            amt ? rs(amt) : "-", rej ? rs(rej) : "-", (e.note || "") + (e.supersededBy ? " · replaced by " + e.supersededBy : ""), e.recordedAt.slice(0, 10), acts] };
        });
        var heads = ["Entry", "What", "Date", "Reference", "Amount", "Rejected", "Note", "Typed in on", ""];
        var t = h("table", { cls: "breakdown stack" }); headRow(t, heads);
        var b = h("tbody");
        rows.forEach(function (r) { var tr = h("tr", r.gone ? { cls: "gone" } : null); r.cells.forEach(function (x, i) { tr.appendChild(cell(heads[i], x, i === 8 ? "acts" : "")); }); b.appendChild(tr); });
        t.appendChild(b);
        c.appendChild(h("div", { cls: "tablewrap", tabindex: "0", role: "region", "aria-label": "Entries for " + row.label }, t));
        box.appendChild(c);
      });
    }).catch(fail);
  }

  // ---------- settings ----------
  function fillSettings() {
    var f = $("#settings-form"), s = state.settings; if (!s) return;
    f.elements.timeLimitYears.value = s.timeLimitYears; f.elements.finalOrderDays.value = s.finalOrderDays; f.elements.confirmed.checked = !!s.confirmed;
  }
  $("#settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var f = ev.target;
    api("PUT", "/api/settings", { timeLimitYears: Number(f.elements.timeLimitYears.value), finalOrderDays: Number(f.elements.finalOrderDays.value), confirmed: f.elements.confirmed.checked })
      .then(function () { flash("Settings saved.", "ok"); return loadState(state.current); }).catch(fail);
  });

  loadState();
})();
