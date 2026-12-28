/* BIR serial-compliant receipt book — the local interface.
 *
 * Every rule lives in the Go package behind /api: serial assignment, the date
 * order check, VAT, withholding, the summary. This file collects what was
 * typed, sends it, and draws the answers. Amounts arrive as integer centavos
 * and are only formatted here, never computed.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * customer name is whatever was typed and goes into the page as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function td(text, className) { return el("td", className, text); }

  function pesos(c) {
    c = Number(c) || 0;
    var sign = c < 0 ? "-" : "";
    c = Math.abs(c);
    var whole = String(Math.floor(c / 100)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    var cents = String(c % 100);
    return sign + whole + "." + (cents.length < 2 ? "0" + cents : cents);
  }
  function qty(m) {
    var s = String(Math.floor(m / 1000));
    var f = String(m % 1000);
    while (f.length < 3) f = "0" + f;
    f = f.replace(/0+$/, "");
    return f ? s + "." + f : s;
  }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      if (params[k] === undefined || params[k] === null || params[k] === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(params[k]));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (res) {
      return res.json().then(function (payload) {
        if (!res.ok) throw new Error((payload && payload.error) || ("the tool returned " + res.status));
        return payload;
      });
    });
  }

  function button(label, className, onClick) {
    var b = el("button", "btn " + (className || "ghost"), label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  /* ---------- state ---------- */

  var state = null;
  var LABELS = { SI: "Invoice", OR: "Official receipt", DR: "Delivery receipt", BS: "Billing statement" };
  var PARTY = { SI: "Buyer (sold to)", OR: "Received from", DR: "Consignee (delivered to)", BS: "Customer (billed to)" };

  function loadState() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      var note = byId("ready-note");
      note.textContent = s.ready ? s.ready + "." : "";
      note.hidden = !s.ready;
      byId("wh-hint").textContent = "ask them. Since " + s.cwtLine.from + " (RR 6-2026) a sale they withhold on shows the tax on its own line";
      fillTypeSelects();
      updateNextHint();
      return s;
    });
  }

  function fillTypeSelects() {
    ["doc-type", "s-type", "sp-type", "book-type"].forEach(function (id) {
      var select = byId(id);
      var keep = select.value;
      var start = id === "book-type" ? 1 : 0;
      while (select.options.length > start) select.remove(start);
      state.types.forEach(function (t) {
        var o = el("option", null, t.code + " · " + t.label);
        o.value = t.code;
        select.appendChild(o);
      });
      if (keep) select.value = keep;
    });
  }

  function typeInfo(code) {
    for (var i = 0; i < state.types.length; i++) if (state.types[i].code === code) return state.types[i];
    return null;
  }

  function updateNextHint() {
    var info = typeInfo(byId("doc-type").value);
    byId("next-hint").textContent = info ? (info.next ? "next is " + info.next : info.note) : "";
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    document.querySelectorAll(".tabs button").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    document.querySelectorAll("section.panel").forEach(function (p) {
      p.hidden = p.id !== "panel-" + name;
    });
    flash("");
    if (name === "book") loadBook();
    if (name === "series") renderSeries();
    if (name === "receivables") loadReceivables();
    if (name === "summary") runSummary();
    if (name === "settings") fillSettings();
  }

  /* ---------- issue ---------- */

  function addLine(values) {
    values = values || {};
    var tr = el("tr");
    function cell(cls, input) { var c = td(null, cls); c.appendChild(input); tr.appendChild(c); return input; }
    function text(name, value, label) {
      var i = el("input"); i.type = "text"; i.name = name; i.value = value || "";
      i.setAttribute("aria-label", label);
      return i;
    }
    cell("desc", text("description", values.description, "Description"));
    cell("qty", text("quantity", values.quantity || "1", "Quantity")).inputMode = "decimal";
    cell("unit", text("unit", values.unit, "Unit"));
    cell("price", text("unitPrice", values.unitPrice, "Unit price")).inputMode = "decimal";
    var vat = el("select"); vat.name = "treatment"; vat.setAttribute("aria-label", "VAT treatment");
    [["vatable", "VATable"], ["exempt", "Exempt"], ["zero", "Zero-rated"]].forEach(function (p) {
      var o = el("option", null, p[1]); o.value = p[0]; vat.appendChild(o);
    });
    cell("vat", vat);
    var rm = td(null, "act");
    rm.appendChild(button("Remove", "ghost small", function () { tr.remove(); }));
    tr.appendChild(rm);
    byId("lines").appendChild(tr);
  }

  function onTypeChange() {
    var t = byId("doc-type").value;
    byId("party-heading").textContent = PARTY[t] || "Buyer";
    byId("lines-block").hidden = !(t === "SI" || t === "DR");
    byId("wh-block").hidden = t !== "SI";
    byId("trip-block").hidden = t !== "DR";
    byId("apply-block").hidden = t !== "OR";
    byId("bill-block").hidden = t !== "BS";
    clear(byId("preview"));
    updateNextHint();
    if (t === "OR" || t === "BS") loadOpenInvoices(t);
    if ((t === "SI" || t === "DR") && !byId("lines").children.length) addLine();
  }

  /* The answer belongs to one customer and one sale, so it is asked again when
     either changes. */
  function clearWithholding() {
    byId("wh-answer").value = "";
    byId("wh-rate").value = "";
    byId("wh-rate-wrap").hidden = true;
  }

  function onWithholding() {
    var yes = byId("wh-answer").value === "yes";
    byId("wh-rate-wrap").hidden = !yes;
    if (yes && !byId("wh-rate").value) byId("wh-rate").value = state.settings.cwtRateText;
  }

  function loadOpenInvoices(t) {
    return api("GET", "/api/receivables").then(function (rows) {
      var body = byId(t === "OR" ? "apply-rows" : "bill-rows");
      clear(body);
      if (!rows.length) {
        var tr = el("tr"); var c = td("No unpaid invoices in the book.", "empty"); c.colSpan = 5; tr.appendChild(c); body.appendChild(tr);
        return;
      }
      rows.forEach(function (r) {
        var tr = el("tr");
        tr.setAttribute("data-serial", r.serial);
        if (t === "OR") {
          tr.appendChild(td("SI " + r.display));
          tr.appendChild(td(r.buyer));
          tr.appendChild(td(pesos(r.balance), "num"));
          ["cash", "cwt"].forEach(function (name) {
            var i = el("input"); i.type = "text"; i.name = name; i.inputMode = "decimal";
            i.setAttribute("aria-label", (name === "cash" ? "Cash for SI " : "Withheld on SI ") + r.display);
            var c = td(null, "num"); c.appendChild(i); tr.appendChild(c);
          });
        } else {
          var box = el("input"); box.type = "checkbox"; box.name = "billed";
          box.setAttribute("aria-label", "Bill SI " + r.display);
          var c = td(); c.appendChild(box); tr.appendChild(c);
          tr.appendChild(td("SI " + r.display));
          tr.appendChild(td(r.date));
          tr.appendChild(td(r.buyer));
          tr.appendChild(td(pesos(r.balance), "num"));
        }
        body.appendChild(tr);
      });
    }).catch(fail);
  }

  function collect() {
    var t = byId("doc-type").value;
    var serialText = byId("doc-serial").value.trim();
    var input = {
      type: t,
      serial: serialText ? parseInt(serialText, 10) || -1 : 0,
      date: byId("doc-date").value,
      buyer: {
        name: byId("buyer-name").value, tin: byId("buyer-tin").value,
        address: byId("buyer-address").value, vatRegistered: byId("buyer-vat").checked
      },
      pricesIncludeVat: byId("incl-vat").checked,
      reference: byId("doc-ref").value, notes: byId("doc-notes").value,
      lines: [], applied: [], billed: []
    };
    if (input.serial < 0) input.serial = -1;
    if (t === "SI") {
      input.withholding = byId("wh-answer").value;
      if (input.withholding === "yes") input.cwtRate = byId("wh-rate").value;
    }
    if (t === "SI" || t === "DR") {
      byId("lines").querySelectorAll("tr").forEach(function (tr) {
        var line = {};
        tr.querySelectorAll("input, select").forEach(function (f) { line[f.name] = f.value; });
        if (line.description || line.unitPrice) input.lines.push(line);
      });
    }
    if (t === "DR") {
      input.trip = { plateNo: byId("trip-plate").value, driver: byId("trip-driver").value,
        origin: byId("trip-origin").value, destination: byId("trip-dest").value };
    }
    if (t === "OR") {
      byId("apply-rows").querySelectorAll("tr[data-serial]").forEach(function (tr) {
        var cash = tr.querySelector("input[name=cash]").value.trim();
        var cwt = tr.querySelector("input[name=cwt]").value.trim();
        if (cash || cwt) input.applied.push({ invoiceSerial: parseInt(tr.getAttribute("data-serial"), 10), cash: cash, cwt: cwt });
      });
    }
    if (t === "BS") {
      byId("bill-rows").querySelectorAll("tr[data-serial]").forEach(function (tr) {
        if (tr.querySelector("input[name=billed]").checked) input.billed.push(parseInt(tr.getAttribute("data-serial"), 10));
      });
    }
    return input;
  }

  function kv(box, label, value, total) {
    box.appendChild(el("span", total ? "t" : null, label));
    box.appendChild(el("span", "kvv" + (total ? " t" : ""), value));
  }

  function renderPreview(d) {
    var out = byId("preview");
    clear(out);
    var card = el("div", "result-primary");
    card.appendChild(el("div", "k", d.serial ? LABELS[d.type] + " no. " + d.display + " would be issued" : "No serial is available yet"));
    card.appendChild(el("div", "v", "₱" + pesos(d.totals.total)));
    var box = el("div", "kv");
    if (d.type === "SI" || d.type === "DR") {
      if (d.sellerVat) {
        kv(box, "VATable sales", pesos(d.totals.vatableSales));
        kv(box, "VAT", pesos(d.totals.vat));
        kv(box, "VAT-exempt sales", pesos(d.totals.exemptSales));
        kv(box, "Zero-rated sales", pesos(d.totals.zeroRatedSales));
      } else {
        kv(box, "Sales (non-VAT)", pesos(d.totals.nonVatSales));
      }
    }
    (d.applied || []).forEach(function (a) {
      kv(box, "SI " + a.invoiceSerial + " withheld (expected ₱" + pesos(a.expectedCwt) + ")", pesos(a.cwt));
    });
    kv(box, d.type === "OR" ? "Cash received" : "Total", pesos(d.totals.total), true);
    if (d.withholding === "yes") {
      kv(box, state.cwtLine.label, pesos(d.totals.cwt));
      kv(box, "Net amount payable", pesos(d.totals.total - (d.totals.cwt || 0)), true);
    }
    card.appendChild(box);
    out.appendChild(card);
    if (d.withholdingOpen) {
      out.appendChild(el("p", "note", "Say above whether this customer withholds tax. Since " + state.cwtLine.from +
        " an invoice for a sale subject to creditable withholding must show the tax on its own line."));
    }
  }

  function preview() {
    api("POST", "/api/preview", collect()).then(function (d) { flash(""); renderPreview(d); }).catch(fail);
  }

  function issue() {
    api("POST", "/api/issue", collect()).then(function (d) {
      flash(LABELS[d.type] + " no. " + d.display + " issued and saved.", "ok");
      resetForm();
      return loadState().then(function () { showPrint(d); });
    }).catch(fail);
  }

  function resetForm() {
    ["doc-serial", "buyer-name", "buyer-tin", "buyer-address", "doc-ref", "doc-notes",
      "trip-plate", "trip-driver", "trip-origin", "trip-dest"].forEach(function (id) { byId(id).value = ""; });
    byId("buyer-vat").checked = false;
    byId("incl-vat").checked = false;
    clearWithholding();
    clear(byId("lines"));
    clear(byId("preview"));
    onTypeChange();
  }

  /* ---------- printable document ---------- */

  function showPrint(d) {
    var box = byId("print-doc");
    clear(box);
    box.appendChild(docSheet(d));
    var note = byId("wh-note");
    note.hidden = !d.withholdingOpen;
    note.textContent = d.withholdingOpen ? "This invoice does not say whether the customer withholds tax. Since " + state.cwtLine.from +
      " an invoice for a sale subject to creditable withholding must show the tax on its own line. If this customer does withhold, you correct it with a credit memo, not by changing this invoice (Revenue Memorandum Circular No. 112-2026). This tool does not issue credit memos. This note is not printed." : "";
    var panel = byId("panel-print");
    panel.hidden = false;
    panel.scrollIntoView({ block: "start" });
  }

  function docSheet(d) {
    var s = state.settings;
    var sheet = el("div", "docsheet");
    var seller = el("div", "seller");
    seller.appendChild(el("div", "nm", s.registeredName));
    if (s.tradeName) seller.appendChild(el("div", null, s.tradeName));
    seller.appendChild(el("div", null, s.address));
    seller.appendChild(el("div", null, (d.sellerVat ? "VAT Reg. TIN: " : "Non-VAT Reg. TIN: ") + s.tin));
    sheet.appendChild(seller);

    var title = el("div", "title");
    var heading = { SI: s.invoiceTitle, OR: "OFFICIAL RECEIPT", DR: "DELIVERY RECEIPT", BS: "BILLING STATEMENT" }[d.type];
    title.appendChild(el("h3", null, heading));
    title.appendChild(el("span", "serial", "No. " + d.display));
    sheet.appendChild(title);
    if (d.status !== "issued") {
      sheet.appendChild(el("div", "stamp", d.status.toUpperCase()));
      sheet.appendChild(el("div", null, "Reason: " + d.voidReason + " (" + d.voidedOn + ")"));
    }

    var who = el("div", "grid2");
    var label = { SI: "Sold to", OR: "Received from", DR: "Delivered to", BS: "Billed to" }[d.type];
    who.appendChild(el("div", null, label + ": " + (d.buyer.name || "")));
    who.appendChild(el("div", null, "Date: " + d.date));
    who.appendChild(el("div", null, "TIN: " + (d.buyer.tin || "")));
    who.appendChild(el("div", null, d.reference ? "Ref.: " + d.reference : ""));
    who.appendChild(el("div", null, "Address: " + (d.buyer.address || "")));
    sheet.appendChild(who);
    if (d.trip) {
      var trip = el("div", "grid2");
      trip.appendChild(el("div", null, "Plate no.: " + d.trip.plateNo));
      trip.appendChild(el("div", null, "Driver: " + d.trip.driver));
      trip.appendChild(el("div", null, "From: " + d.trip.origin));
      trip.appendChild(el("div", null, "To: " + d.trip.destination));
      sheet.appendChild(trip);
    }

    if (d.lines && d.lines.length) {
      var table = el("table");
      var head = el("tr");
      ["Description", "Qty", "Unit", "Unit price", "Amount"].forEach(function (h, i) { head.appendChild(el("th", i ? "num" : null, h)); });
      table.appendChild(head);
      d.lines.forEach(function (l) {
        var tr = el("tr");
        var desc = l.description + (d.type === "SI" && d.sellerVat && l.treatment !== "vatable" ? (l.treatment === "zero" ? " (zero-rated)" : " (VAT-exempt)") : "");
        tr.appendChild(td(desc));
        tr.appendChild(td(qty(l.quantity), "num"));
        tr.appendChild(td(l.unit || "", "num"));
        tr.appendChild(td(l.unitPrice ? pesos(l.unitPrice) : "", "num"));
        tr.appendChild(td(l.amount ? pesos(l.amount) : "", "num"));
        table.appendChild(tr);
      });
      sheet.appendChild(table);
    }
    if (d.applied && d.applied.length) {
      var pay = el("table");
      var ph = el("tr");
      ["In payment of", "Cash", "Tax withheld"].forEach(function (h, i) { ph.appendChild(el("th", i ? "num" : null, h)); });
      pay.appendChild(ph);
      d.applied.forEach(function (a) {
        var tr = el("tr");
        tr.appendChild(td("Invoice no. " + a.invoiceSerial));
        tr.appendChild(td(pesos(a.cash), "num"));
        tr.appendChild(td(pesos(a.cwt), "num"));
        pay.appendChild(tr);
      });
      sheet.appendChild(pay);
    }

    var tot = el("div", "tot");
    function row(label, value, big) {
      var r = el("div", big ? "big" : null);
      r.appendChild(el("span", null, label)); r.appendChild(el("span", null, "₱" + pesos(value)));
      tot.appendChild(r);
    }
    if (d.type === "SI") {
      if (d.sellerVat) {
        row("VATable sales", d.totals.vatableSales);
        row("VAT-exempt sales", d.totals.exemptSales);
        row("Zero-rated sales", d.totals.zeroRatedSales);
        row("VAT (" + (d.vatRate / 100) + "%)", d.totals.vat);
      }
      row("TOTAL AMOUNT DUE", d.totals.total, true);
      if (d.withholding === "yes") {
        row(state.cwtLine.label + " (" + (d.cwtRate / 100) + "%)", d.totals.cwt || 0);
        row("NET AMOUNT PAYABLE", d.totals.total - (d.totals.cwt || 0), true);
      }
    } else if (d.type === "OR") {
      row("Amount received", d.totals.total, true);
    } else if (d.type === "BS") {
      row("TOTAL DUE", d.totals.total, true);
    } else if (d.totals.total) {
      row("Total", d.totals.total, true);
    }
    sheet.appendChild(tot);

    var sign = el("div", "sign");
    sign.appendChild(el("div", null, d.type === "DR" ? "Received in good order by (name, signature, date)" : "Received by"));
    sign.appendChild(el("div", null, "Authorised signature"));
    sheet.appendChild(sign);

    var foot = el("div", "foot");
    if (d.series) {
      var atp = d.series.atpNumber ? "ATP No. " + d.series.atpNumber + " dated " + d.series.atpDate : "No ATP number recorded";
      var width = String(d.series.to).length;
      var pad = function (n) { n = String(n); while (n.length < width) n = "0" + n; return n; };
      foot.appendChild(el("div", null, atp + " · Approved series " + pad(d.series.from) + "–" + pad(d.series.to)));
    }
    if (d.type !== "SI") foot.appendChild(el("div", null, "Supplementary document. This is not an invoice and is not valid for claim of input tax."));
    if (!d.sellerVat && s.nonVatNotice) foot.appendChild(el("div", null, s.nonVatNotice));
    if (d.notes) foot.appendChild(el("div", null, "Notes: " + d.notes));
    sheet.appendChild(foot);
    return sheet;
  }

  function openDoc(type, serial) {
    api("GET", "/api/document" + query({ type: type, serial: serial })).then(showPrint).catch(fail);
  }

  /* ---------- book ---------- */

  function statusChip(status) {
    return el("span", "chip " + (status === "issued" ? "ok" : status === "void" ? "bad" : "warn"), status);
  }

  function loadBook() {
    var params = { type: byId("book-type").value, from: byId("book-from").value, to: byId("book-to").value };
    api("GET", "/api/documents" + query(params)).then(function (docs) {
      var body = byId("book-table").querySelector("tbody");
      clear(body);
      byId("book-empty").hidden = docs.length > 0;
      docs.forEach(function (d) {
        var tr = el("tr", d.status === "issued" ? null : "dim");
        tr.appendChild(td(d.label));
        tr.appendChild(td(d.display));
        tr.appendChild(td(d.date));
        var st = td(); st.appendChild(statusChip(d.status));
        if (d.type === "OR" && d.status === "issued" && d.applied) {
          var withheld = 0;
          d.applied.forEach(function (a) { withheld += a.cwt; });
          if (withheld) st.appendChild(el("span", "chip " + (d.form2307 ? "ok" : "warn"), d.form2307 ? "2307 in" : "2307 owed"));
        }
        tr.appendChild(st);
        tr.appendChild(td(d.buyer.name || ""));
        tr.appendChild(td(d.status === "issued" && d.totals.total ? pesos(d.totals.total) : "", "num"));
        tr.appendChild(td(d.type === "SI" && d.status === "issued" ? pesos(d.balance) : "", "num"));
        var act = td(null, "act");
        if (d.status !== "spoiled") act.appendChild(button("View", "ghost small", function () { openDoc(d.type, d.serial); }));
        if (d.status === "issued") {
          act.appendChild(button("Void", "ghost small", function () { voidDoc(d); }));
          if (d.type === "OR" && d.applied && d.applied.some(function (a) { return a.cwt > 0; })) {
            act.appendChild(button(d.form2307 ? "2307 not in" : "2307 received", "ghost small", function () { toggle2307(d); }));
          }
        }
        tr.appendChild(act);
        body.appendChild(tr);
      });
    }).catch(fail);
  }

  function voidDoc(d) {
    var reason = window.prompt("Why is " + d.label + " no. " + d.display + " void? The serial stays in the book.");
    if (reason === null) return;
    api("POST", "/api/void", { type: d.type, serial: d.serial, reason: reason, on: state.today }).then(function () {
      flash(d.label + " no. " + d.display + " is void.", "ok");
      loadBook();
    }).catch(fail);
  }

  function toggle2307(d) {
    var body = { serial: d.serial, received: !d.form2307, on: state.today };
    if (body.received) {
      var on = window.prompt("Date the customer's Form 2307 was received (YYYY-MM-DD)", state.today);
      if (on === null) return;
      body.on = on;
    }
    api("POST", "/api/2307", body).then(function () { loadBook(); }).catch(fail);
  }

  /* ---------- series ---------- */

  function renderSeries() {
    var list = byId("series-list");
    clear(list);
    if (!state.series.length) {
      list.appendChild(el("p", "empty", "No ranges yet. Add the range printed under each Authority to Print below."));
      return;
    }
    state.series.forEach(function (r) {
      var s = r.series;
      var width = String(s.to).length;
      var pad = function (n) { n = String(n); while (n.length < width) n = "0" + n; return n; };
      var box = el("div", "series");
      var head = el("div", "head");
      head.appendChild(el("strong", null, LABELS[s.type] + " " + pad(s.from) + "–" + pad(s.to)));
      head.appendChild(el("span", "meta", s.atpNumber ? "ATP " + s.atpNumber + " · " + s.atpDate : "no ATP · " + s.atpDate));
      if (s.closed) head.appendChild(el("span", "chip", "closed"));
      if (r.exhausted) head.appendChild(el("span", "chip", "used up"));
      if (r.gapCount) head.appendChild(el("span", "chip bad", r.gapCount + " unaccounted"));
      if (r.lowWater) head.appendChild(el("span", "chip warn", "running low"));
      if (r.expired) head.appendChild(el("span", "chip bad", "past validity"));
      box.appendChild(head);
      var bar = el("div", "bar");
      var fill = el("span");
      var size = s.to - s.from + 1;
      fill.style.width = Math.min(100, Math.round(((size - r.left) * 100) / size)) + "%";
      bar.appendChild(fill);
      box.appendChild(bar);
      var nums = el("div", "nums");
      nums.appendChild(el("span", null, "Issued " + r.issued));
      nums.appendChild(el("span", null, "Void " + r.voided));
      nums.appendChild(el("span", null, "Spoiled " + r.spoiled));
      nums.appendChild(el("span", null, "Left " + r.left));
      nums.appendChild(el("span", null, r.next ? "Next " + pad(r.next) : "No serial left"));
      box.appendChild(nums);
      if (r.gaps.length) {
        var gaps = r.gaps.map(function (g) { return g.from === g.to ? pad(g.from) : pad(g.from) + "–" + pad(g.to); });
        box.appendChild(el("div", "meta", "Gaps: " + gaps.join(", ")));
      }
      if (r.warnings.length) {
        var ul = el("ul", "warn");
        r.warnings.forEach(function (w) { ul.appendChild(el("li", null, w)); });
        box.appendChild(ul);
      }
      var row = el("div", "btnrow");
      row.appendChild(button(s.closed ? "Reopen" : "Close range", "ghost small", function () {
        api("PUT", "/api/series", { id: s.id, closed: !s.closed }).then(loadState).then(renderSeries).catch(fail);
      }));
      if (!r.used) {
        row.appendChild(button("Remove", "ghost small", function () {
          api("DELETE", "/api/series" + query({ id: s.id })).then(loadState).then(renderSeries).catch(fail);
        }));
      }
      box.appendChild(row);
      list.appendChild(box);
    });
  }

  function addSeries() {
    var body = {
      type: byId("s-type").value, atpNumber: byId("s-atp").value, atpDate: byId("s-atpdate").value,
      from: parseInt(byId("s-from").value, 10) || 0, to: parseInt(byId("s-to").value, 10) || 0,
      expiresOn: byId("s-exp").value, note: byId("s-note").value
    };
    api("POST", "/api/series", body).then(function () {
      flash("Range added.", "ok");
      ["s-atp", "s-from", "s-to", "s-exp", "s-note"].forEach(function (id) { byId(id).value = ""; });
      return loadState();
    }).then(renderSeries).catch(fail);
  }

  function spoil() {
    var body = { type: byId("sp-type").value, serial: parseInt(byId("sp-serial").value, 10) || 0,
      reason: byId("sp-reason").value, on: state.today };
    api("POST", "/api/spoil", body).then(function () {
      flash("Leaf recorded as spoiled.", "ok");
      byId("sp-serial").value = ""; byId("sp-reason").value = "";
      return loadState();
    }).then(renderSeries).catch(fail);
  }

  /* ---------- receivables ---------- */

  function loadReceivables() {
    api("GET", "/api/receivables").then(function (rows) {
      var body = byId("recv-table").querySelector("tbody");
      clear(body);
      byId("recv-empty").hidden = rows.length > 0;
      rows.forEach(function (r) {
        var tr = el("tr");
        tr.appendChild(td("SI " + r.display));
        tr.appendChild(td(r.date));
        tr.appendChild(td(r.buyer));
        tr.appendChild(td(pesos(r.total), "num"));
        tr.appendChild(td(pesos(r.settled), "num"));
        tr.appendChild(td(pesos(r.balance), "num"));
        tr.appendChild(td(r.days, "num"));
        body.appendChild(tr);
      });
    }).catch(fail);
  }

  /* ---------- summary ---------- */

  function runSummary() {
    var params = { from: byId("sum-from").value, to: byId("sum-to").value };
    byId("dl-sales").href = "/api/sales-journal.csv" + query(params);
    byId("dl-cash").href = "/api/cash-receipts.csv" + query(params);
    byId("dl-eis").href = "/api/eis.json" + query(params);
    api("GET", "/api/summary" + query(params)).then(function (s) {
      byId("sum-from").value = s.from; byId("sum-to").value = s.to;
      var out = byId("summary-out");
      clear(out);

      var counts = el("div", "counts");
      s.types.forEach(function (t) {
        var c = el("div", "c");
        c.appendChild(el("div", "n", t.issued));
        c.appendChild(el("div", "l", t.label + (t.first ? " " + t.first + "–" + t.last : "")));
        if (t.void || t.spoiled) c.appendChild(el("div", "l", t.void + " void · " + t.spoiled + " spoiled"));
        counts.appendChild(c);
      });
      out.appendChild(counts);

      var head = el("div", "result-primary");
      head.appendChild(el("div", "k", "Gross sales on " + s.sales.count + " invoice(s)"));
      head.appendChild(el("div", "v", "₱" + pesos(s.sales.total)));
      var box = el("div", "kv");
      if (s.seller.vatRegistered) {
        kv(box, "VATable sales", pesos(s.sales.vatableSales));
        kv(box, "Output VAT", pesos(s.sales.vat));
        kv(box, "VAT-exempt sales", pesos(s.sales.exemptSales));
        kv(box, "Zero-rated sales", pesos(s.sales.zeroRatedSales));
      }
      if (s.sales.nonVatSales) kv(box, "Non-VAT sales", pesos(s.sales.nonVatSales));
      kv(box, "Cash collected (" + s.collections.count + " OR)", pesos(s.collections.cash));
      kv(box, "Tax withheld by customers", pesos(s.collections.cwt));
      kv(box, "  of which Form 2307 in hand", pesos(s.received2307));
      kv(box, "Invoices settled", pesos(s.collections.settled), true);
      head.appendChild(box);
      out.appendChild(head);

      if (s.months.length) {
        out.appendChild(el("h3", "sub", "By month"));
        var mt = el("table", "breakdown");
        var mh = el("tr");
        ["Month", "Invoices", "VATable", "VAT", "Gross sales", "Cash collected", "Withheld"].forEach(function (h, i) { mh.appendChild(el("th", i ? "num" : null, h)); });
        mt.appendChild(mh);
        s.months.forEach(function (m) {
          var tr = el("tr");
          tr.appendChild(td(m.month));
          tr.appendChild(td(m.sales.count, "num"));
          tr.appendChild(td(pesos(m.sales.vatableSales), "num"));
          tr.appendChild(td(pesos(m.sales.vat), "num"));
          tr.appendChild(td(pesos(m.sales.total), "num"));
          tr.appendChild(td(pesos(m.collections.cash), "num"));
          tr.appendChild(td(pesos(m.collections.cwt), "num"));
          mt.appendChild(tr);
        });
        var wrap = el("div", "tablewrap"); wrap.appendChild(mt); out.appendChild(wrap);
      }

      out.appendChild(el("h3", "sub", "Form 2307 still owed by customers"));
      if (!s.pending2307.length) {
        out.appendChild(el("p", "empty", "None: every withholding in this period is covered by a 2307 you have marked received."));
      } else {
        var pt = el("table", "breakdown");
        var ph = el("tr");
        ["Quarter", "Customer", "TIN", "Withheld", "Official receipts"].forEach(function (h, i) { ph.appendChild(el("th", i === 3 ? "num" : null, h)); });
        pt.appendChild(ph);
        s.pending2307.forEach(function (p) {
          var tr = el("tr");
          tr.appendChild(td(p.quarter));
          tr.appendChild(td(p.buyer));
          tr.appendChild(td(p.tin));
          tr.appendChild(td(pesos(p.cwt), "num"));
          tr.appendChild(td(p.receipts.join(", ")));
          pt.appendChild(tr);
        });
        var w2 = el("div", "tablewrap"); w2.appendChild(pt); out.appendChild(w2);
      }
    }).catch(fail);
  }

  /* ---------- settings ---------- */

  function fillSettings() {
    var s = state.settings;
    byId("st-name").value = s.registeredName; byId("st-trade").value = s.tradeName;
    byId("st-tin").value = s.tin; byId("st-vat").checked = s.vatRegistered;
    byId("st-address").value = s.address; byId("st-title").value = s.invoiceTitle;
    byId("st-nonvat").value = s.nonVatNotice; byId("st-vatrate").value = s.vatRateText;
    byId("st-threshold").value = s.thresholdText; byId("st-cwt").value = s.cwtRateText;
    byId("st-low").value = s.lowWater;
  }

  function saveSettings() {
    var body = {
      registeredName: byId("st-name").value, tradeName: byId("st-trade").value, tin: byId("st-tin").value,
      address: byId("st-address").value, vatRegistered: byId("st-vat").checked,
      invoiceTitle: byId("st-title").value, nonVatNotice: byId("st-nonvat").value,
      vatRate: byId("st-vatrate").value, buyerInfoThreshold: byId("st-threshold").value,
      cwtRate: byId("st-cwt").value, lowWater: parseInt(byId("st-low").value, 10) || 0
    };
    api("PUT", "/api/settings", body).then(function () {
      return loadState();
    }).then(function () { fillSettings(); flash("Saved.", "ok"); }).catch(fail);
  }

  /* ---------- wiring ---------- */

  document.querySelectorAll(".tabs button").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
  });
  byId("doc-type").addEventListener("change", onTypeChange);
  byId("wh-answer").addEventListener("change", onWithholding);
  ["buyer-name", "buyer-tin"].forEach(function (id) { byId(id).addEventListener("change", clearWithholding); });
  byId("add-line").addEventListener("click", function () { addLine(); });
  byId("do-preview").addEventListener("click", preview);
  byId("do-issue").addEventListener("click", issue);
  byId("do-clear").addEventListener("click", resetForm);
  ["book-type", "book-from", "book-to"].forEach(function (id) { byId(id).addEventListener("change", loadBook); });
  byId("add-series").addEventListener("click", addSeries);
  byId("do-spoil").addEventListener("click", spoil);
  byId("sum-run").addEventListener("click", runSummary);
  byId("save-settings").addEventListener("click", saveSettings);
  byId("do-print").addEventListener("click", function () {
    document.body.classList.add("printing");
    window.print();
    document.body.classList.remove("printing");
  });
  byId("close-print").addEventListener("click", function () { byId("panel-print").hidden = true; });

  loadState().then(function (s) {
    byId("doc-date").value = s.today;
    byId("s-atpdate").value = s.today;
    onTypeChange();
    if (s.ready) showTab("settings");
  }).catch(fail);
})();
