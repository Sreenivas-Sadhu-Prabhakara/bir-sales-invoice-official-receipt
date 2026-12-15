/* BIR Sales Invoice & Official Receipt Issuer — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them. In particular it does no money arithmetic at all: amounts
 * travel as decimal strings, the breakdown comes back worked out, and there is
 * no second copy of the VAT split here to drift out of step with the one that
 * is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a customer's name or a description is whatever the owner typed, and it goes
 * into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* Money arrives as a decimal string and is shown with a peso sign and
     grouping. Nothing is parsed back into a number. */
  function peso(text) {
    if (text === undefined || text === null || text === "") return "₱0.00";
    var s = String(text), sign = "";
    if (s.charAt(0) === "-") { sign = "-"; s = s.slice(1); }
    var bits = s.split("."), whole = bits[0], frac = bits.length > 1 ? bits[1] : "00";
    var grouped = "";
    while (whole.length > 3) { grouped = "," + whole.slice(-3) + grouped; whole = whole.slice(0, -3); }
    return sign + "₱" + whole + grouped + "." + frac;
  }

  function isZero(text) {
    return !text || String(text).replace(/[^0-9]/g, "").replace(/^0+/, "") === "";
  }

  /* ---------- state the page keeps ---------- */

  var state = null;         // the last /api/state payload
  var invoiceLines = [];    // the rows in the invoice form
  var openInvoices = [];    // the last /api/outstanding payload
  var applying = {};        // invoice number -> the amount typed against it
  var lastReview = {};      // kind -> the last /api/review payload
  var printing = null;      // the document shown in the print panel
  var reviewTimer = {};

  function nextFor(kind) {
    if (!state) return null;
    for (var i = 0; i < state.next.length; i++) {
      if (state.next[i].kind === kind) return state.next[i];
    }
    return null;
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    var buttons = document.querySelectorAll(".tabs button");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].setAttribute("aria-pressed", buttons[i].getAttribute("data-tab") === name ? "true" : "false");
    }
    ["invoice", "receipt", "documents", "books", "registration"].forEach(function (panel) {
      byId("panel-" + panel).hidden = panel !== name;
    });
    if (name === "receipt") loadOpen();
    if (name === "books") loadBooks();
  }

  /* ---------- the strip above the tabs ---------- */

  function renderStatus() {
    var line = byId("statusline");
    clear(line);
    if (!state) return;

    function cell(key, value, note, level) {
      var box = el("div", "s" + (level ? " " + level : ""));
      box.appendChild(el("div", "k", key));
      var v = el("div", "v", value);
      if (note) v.appendChild(el("small", null, note));
      box.appendChild(v);
      line.appendChild(box);
    }

    if (!state.configured) {
      cell("Registration", "Not set up yet",
        "Open Registration and put in your registered name, taxpayer number and address before issuing anything.", "bad");
    } else {
      cell("Issuing as", state.seller.registeredName,
        (state.seller.businessStyle ? state.seller.businessStyle + " · " : "") +
        "TIN " + state.sellerTINFormatted + (state.seller.branchCode ? "-" + state.seller.branchCode : ""), "ok");
      cell("VAT status", state.seller.vatRegistered ? "VAT-registered" : "Not registered for VAT",
        state.seller.vatRegistered
          ? "VAT at " + state.seller.vatRate + "% shown separately on every invoice"
          : (state.seller.eightPercentElected
            ? "8% income tax elected, so no percentage tax is accrued"
            : "percentage tax at " + state.seller.percentageTaxRate + "% — " + state.defaults.verifyNote));
    }

    state.next.forEach(function (next) {
      if (next.problem) {
        cell("Next " + next.kind, "none", next.problem, "bad");
      } else {
        cell("Next " + next.kind, next.label, next.title);
      }
    });

    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
  }

  /* ---------- findings ---------- */

  function renderFindings(findings) {
    var list = el("ul", "findings");
    (findings || []).forEach(function (finding) {
      var item = el("li", finding.level);
      item.appendChild(el("span", "lv", finding.level));
      item.appendChild(document.createTextNode(finding.message));
      if (finding.basis) item.appendChild(el("span", "basis", finding.basis));
      list.appendChild(item);
    });
    return list;
  }

  /* ---------- the invoice form ---------- */

  function blankLine() {
    return {
      description: "", unit: "", qty: "1", unitPrice: "",
      treatment: state && state.seller.vatRegistered ? "vatable" : "percentage"
    };
  }

  function renderLines() {
    var body = byId("inv-lines").querySelector("tbody");
    clear(body);
    var nets = (lastReview.invoice && lastReview.invoice.totals && lastReview.invoice.totals.lineNet) || [];

    invoiceLines.forEach(function (line, index) {
      var row = el("tr");

      function input(field, className, attrs) {
        var cell = el("td");
        var box = document.createElement("input");
        box.type = "text";
        box.value = line[field];
        if (className) box.className = className;
        Object.keys(attrs || {}).forEach(function (key) { box.setAttribute(key, attrs[key]); });
        box.addEventListener("input", function () { line[field] = box.value; queueReview("invoice"); });
        cell.appendChild(box);
        row.appendChild(cell);
      }

      input("description", null, { placeholder: "Professional services for June 2026" });
      input("unit", null, { placeholder: "hour, month, job" });
      input("qty", "num", { inputmode: "decimal" });
      input("unitPrice", "num", { inputmode: "decimal" });

      var treatmentCell = el("td");
      var select = document.createElement("select");
      (state ? state.treatments : []).forEach(function (treatment) {
        var option = el("option", null, treatment.label);
        option.value = treatment.code;
        if (treatment.code === line.treatment) option.selected = true;
        select.appendChild(option);
      });
      select.addEventListener("change", function () { line.treatment = select.value; queueReview("invoice"); });
      treatmentCell.appendChild(select);
      row.appendChild(treatmentCell);

      row.appendChild(el("td", "num mono", peso(nets[index])));

      var acts = el("td", "acts");
      var remove = el("button", "danger", "Remove");
      remove.type = "button";
      remove.addEventListener("click", function () {
        invoiceLines.splice(index, 1);
        if (invoiceLines.length === 0) invoiceLines.push(blankLine());
        renderLines();
        queueReview("invoice");
      });
      acts.appendChild(remove);
      row.appendChild(acts);

      body.appendChild(row);
    });
  }

  function invoiceDraft() {
    var replaces = byId("inv-replaces").value;
    return {
      kind: "invoice",
      date: byId("inv-date").value || null,
      atc: byId("inv-atc").value,
      buyer: {
        name: byId("inv-buyer-name").value,
        businessStyle: byId("inv-buyer-style").value,
        address: byId("inv-buyer-address").value,
        tin: byId("inv-buyer-tin").value,
        vatRegistered: byId("inv-buyer-vat").checked
      },
      lines: invoiceLines.map(function (line) {
        return {
          description: line.description,
          unit: line.unit,
          qty: line.qty === "" ? "0" : line.qty,
          unitPrice: line.unitPrice === "" ? "0" : line.unitPrice,
          treatment: line.treatment
        };
      }),
      priceIncludesVAT: byId("inv-inclusive").checked,
      reference: byId("inv-reference").value,
      remarks: byId("inv-remarks").value,
      replaces: replaces ? Number(replaces) : 0
    };
  }

  function receiptDraft() {
    var applied = [];
    openInvoices.forEach(function (open) {
      var amount = applying[open.number];
      if (amount && !isZero(amount)) applied.push({ invoiceNumber: open.number, amount: amount });
    });
    return {
      kind: "receipt",
      date: byId("rec-date").value || null,
      atc: byId("rec-atc").value,
      buyer: receiptBuyer(applied),
      appliedTo: applied,
      taxWithheld: byId("rec-withheld").value || "0",
      paymentMeans: byId("rec-means").value,
      remarks: byId("rec-remarks").value
    };
  }

  /* The customer on a receipt is the customer on the invoices it settles;
     there is nothing to type and nothing to get wrong. */
  function receiptBuyer(applied) {
    for (var i = 0; i < applied.length; i++) {
      for (var j = 0; j < state.documents.length; j++) {
        var doc = state.documents[j];
        if (doc.kind === "invoice" && doc.number === applied[i].invoiceNumber) return doc.buyer;
      }
    }
    return { name: "", businessStyle: "", address: "", tin: "", vatRegistered: false };
  }

  function queueReview(kind) {
    clearTimeout(reviewTimer[kind]);
    reviewTimer[kind] = setTimeout(function () { review(kind); }, 180);
  }

  function review(kind) {
    var draft = kind === "invoice" ? invoiceDraft() : receiptDraft();
    return api("POST", "/api/review", draft).then(function (payload) {
      lastReview[kind] = payload;
      renderReview(kind, payload);
      if (kind === "invoice") renderLines();
    }).catch(fail);
  }

  function renderReview(kind, payload) {
    var host = byId(kind === "invoice" ? "inv-review" : "rec-review");
    clear(host);

    var panel = el("div", "breakdown-panel");
    panel.appendChild(el("h3", null, payload.heading || (kind === "invoice" ? "Sales invoice" : "Official receipt")));
    var dl = el("dl");

    function row(key, value, className) {
      dl.appendChild(el("dt", className, key));
      dl.appendChild(el("dd", className, value));
    }

    if (kind === "invoice") {
      var totals = payload.totals || {};
      if (!isZero(totals.vatableSales)) row("VATable sales", peso(totals.vatableSales));
      if (!isZero(totals.zeroRatedSales)) row("Zero-rated sales", peso(totals.zeroRatedSales));
      if (!isZero(totals.exemptSales)) row("VAT-exempt sales", peso(totals.exemptSales));
      if (!isZero(totals.nonVATSales)) row("Non-VAT sales", peso(totals.nonVATSales));
      if (!isZero(totals.vat)) row("VAT (" + state.seller.vatRate + "%)", peso(totals.vat));
      row("Total amount due", peso(totals.total), "total");
    } else {
      row("Applied to invoices", peso(payload.applied));
      if (!isZero(payload.expectedWithholding)) {
        row("Withholding at " + state.seller.withholdingRate + "% would be " +
          peso(payload.expectedWithholding), state.defaults.verifyNote, "sub2");
      }
      row("Tax withheld", peso(byId("rec-withheld").value || "0"));
      row("Cash received", peso(payload.cash), "total");
    }
    panel.appendChild(dl);
    host.appendChild(panel);

    if (payload.findings && payload.findings.length) host.appendChild(renderFindings(payload.findings));

    byId(kind === "invoice" ? "inv-issue" : "rec-issue").disabled = !!payload.blocked;
    var badge = byId(kind === "invoice" ? "invoice-next" : "receipt-next");
    badge.textContent = payload.nextLabel || "no number";
    badge.className = payload.nextLabel ? "nextnum" : "nextnum none";
  }

  function issue(kind) {
    var draft = kind === "invoice" ? invoiceDraft() : receiptDraft();
    api("POST", "/api/issue", draft).then(function (doc) {
      flash(doc.title + " " + doc.label + " issued, dated " + doc.date + ". It cannot be edited or deleted — only cancelled, with the correction on a new number.", "ok");
      if (kind === "invoice") {
        invoiceLines = [blankLine()];
        byId("inv-reference").value = "";
        byId("inv-remarks").value = "";
        byId("inv-replaces").value = "";
      } else {
        applying = {};
        byId("rec-withheld").value = "";
        byId("rec-means").value = "";
        byId("rec-remarks").value = "";
      }
      printing = doc;
      return load().then(function () {
        if (kind === "receipt") return loadOpen();
        return null;
      });
    }).catch(fail);
  }

  /* ---------- open invoices, for the receipt form ---------- */

  function loadOpen() {
    return api("GET", "/api/outstanding").then(function (payload) {
      openInvoices = payload || [];
      var body = byId("rec-open").querySelector("tbody");
      clear(body);
      byId("rec-open-empty").hidden = openInvoices.length > 0;

      openInvoices.forEach(function (open) {
        var row = el("tr");

        var tick = el("td");
        var box = document.createElement("input");
        box.type = "checkbox";
        box.checked = applying[open.number] !== undefined;
        tick.appendChild(box);
        row.appendChild(tick);

        row.appendChild(el("td", "mono", open.label));
        row.appendChild(el("td", "mono", open.date));
        row.appendChild(el("td", null, open.buyer || "—"));
        row.appendChild(el("td", "num mono", peso(open.total)));
        row.appendChild(el("td", "num mono", peso(open.outstanding)));

        var amountCell = el("td");
        var amount = document.createElement("input");
        amount.type = "text";
        amount.className = "num";
        amount.setAttribute("inputmode", "decimal");
        amount.value = applying[open.number] || "";
        amount.addEventListener("input", function () {
          applying[open.number] = amount.value;
          box.checked = !isZero(amount.value);
          queueReview("receipt");
        });
        amountCell.appendChild(amount);
        row.appendChild(amountCell);

        box.addEventListener("change", function () {
          if (box.checked) {
            applying[open.number] = open.outstanding;
            amount.value = open.outstanding;
          } else {
            delete applying[open.number];
            amount.value = "";
          }
          queueReview("receipt");
        });

        body.appendChild(row);
      });
      return review("receipt");
    }).catch(fail);
  }

  /* ---------- documents ---------- */

  function renderDocuments() {
    var body = byId("doc-table").querySelector("tbody");
    clear(body);
    var wantKind = byId("doc-kind").value;
    var wantStatus = byId("doc-status").value;
    var shown = 0;

    state.documents.forEach(function (doc) {
      if (wantKind && doc.kind !== wantKind) return;
      if (wantStatus && doc.status !== wantStatus) return;
      shown++;

      var row = el("tr", doc.status === "issued" ? null : doc.status);
      var number = el("td", "mono");
      number.appendChild(el("span", null, doc.label));
      number.appendChild(el("span", "sub2", doc.title));
      row.appendChild(number);
      row.appendChild(el("td", "mono", doc.date));

      var who = el("td");
      who.appendChild(el("span", null, doc.buyer && doc.buyer.name ? doc.buyer.name : "—"));
      if (doc.replaces) who.appendChild(el("span", "sub2", "replaces number " + doc.replaces));
      if (doc.reason) who.appendChild(el("span", "sub2", doc.reason));
      row.appendChild(who);

      row.appendChild(el("td", "mono", doc.atc || "—"));
      row.appendChild(el("td", "num mono",
        doc.kind === "invoice" ? peso(doc.totals && doc.totals.total) : peso(doc.cashReceived)));

      var status = el("td");
      status.appendChild(el("span", "chip " + doc.status, doc.status));
      row.appendChild(status);

      var acts = el("td", "acts");
      if (doc.status !== "spoiled") {
        var show = el("button", null, "Print");
        show.type = "button";
        show.addEventListener("click", function () { printing = doc; renderPrint(); });
        acts.appendChild(show);
      }
      if (doc.status === "issued") {
        var cancel = el("button", "danger", "Cancel");
        cancel.type = "button";
        cancel.addEventListener("click", function () { cancelDocument(doc); });
        acts.appendChild(cancel);
      }
      row.appendChild(acts);
      body.appendChild(row);
    });

    byId("doc-empty").hidden = shown > 0;
    renderPrint();
  }

  function cancelDocument(doc) {
    var reason = window.prompt(
      "Cancelling " + doc.label + " keeps its number and its contents and takes it out of the sales figures. " +
      "The correction goes out on a new number that cites this one.\n\nWhy is it being cancelled?");
    if (reason === null) return;
    api("POST", "/api/cancel", { kind: doc.kind, number: doc.number, reason: reason, on: null })
      .then(function (cancelled) {
        flash(cancelled.label + " cancelled. Issue the correction on the next number and put " +
          cancelled.number + " in “replaces”.", "ok");
        printing = cancelled;
        return load();
      }).catch(fail);
  }

  function renderPrint() {
    var host = byId("doc-print");
    clear(host);
    if (!printing || !state) return;

    var doc = null;
    for (var i = 0; i < state.documents.length; i++) {
      if (state.documents[i].kind === printing.kind && state.documents[i].number === printing.number) {
        doc = state.documents[i];
      }
    }
    if (!doc) return;

    var sheet = el("div", "doc");
    var head = el("div", "head");
    head.appendChild(el("div", "who", state.seller.registeredName));
    if (state.seller.businessStyle) head.appendChild(el("div", "meta", state.seller.businessStyle));
    head.appendChild(el("div", "meta", state.seller.address));
    head.appendChild(el("div", "meta", "TIN " + state.sellerTINFormatted +
      (state.seller.branchCode ? "-" + state.seller.branchCode : "") +
      (state.seller.revenueDistrictOffice ? " · RDO " + state.seller.revenueDistrictOffice : "")));
    head.appendChild(el("div", "title", docHeading(doc)));
    head.appendChild(el("div", "no", doc.label));
    sheet.appendChild(head);

    if (doc.status === "cancelled") {
      sheet.appendChild(el("div", "cancelband",
        "CANCELLED on " + doc.cancelledOn + " — " + doc.reason));
    }

    var to = el("div", "to");
    function pair(key, value) {
      var box = el("div");
      box.appendChild(el("div", "k", key));
      box.appendChild(el("div", "v", value || "—"));
      to.appendChild(box);
    }
    pair("Date", doc.date);
    pair("Registered name of customer", doc.buyer && doc.buyer.name);
    pair("Business style", doc.buyer && doc.buyer.businessStyle);
    pair("Address", doc.buyer && doc.buyer.address);
    pair("TIN", doc.buyer && doc.buyer.tin ? formatTIN(doc.buyer.tin) : "");
    pair("ATC", doc.atc);
    if (doc.reference) pair("Reference", doc.reference);
    if (doc.replaces) pair("Replaces", String(doc.replaces));
    sheet.appendChild(to);

    if (doc.kind === "invoice") {
      var table = el("table");
      var thead = el("thead");
      var headRow = el("tr");
      ["Description", "Qty", "Unit cost", "Treatment", "Amount"].forEach(function (title, index) {
        headRow.appendChild(el("th", index >= 1 && index !== 3 ? "num" : null, title));
      });
      thead.appendChild(headRow);
      table.appendChild(thead);
      var tbody = el("tbody");
      (doc.lines || []).forEach(function (line, index) {
        var row = el("tr");
        var what = el("td", null, line.description);
        if (line.unit) what.appendChild(el("span", "sub2", "per " + line.unit));
        row.appendChild(what);
        row.appendChild(el("td", "num", line.qty));
        row.appendChild(el("td", "num", peso(line.unitPrice)));
        row.appendChild(el("td", null, treatmentLabel(line.treatment)));
        row.appendChild(el("td", "num", peso(doc.totals.lineNet && doc.totals.lineNet[index])));
        tbody.appendChild(row);
      });
      table.appendChild(tbody);
      sheet.appendChild(table);

      var totals = el("div", "to");
      function money(key, value) {
        var box = el("div");
        box.appendChild(el("div", "k", key));
        box.appendChild(el("div", "v", peso(value)));
        totals.appendChild(box);
      }
      if (state.seller.vatRegistered) {
        money("VATable sales", doc.totals.vatableSales);
        money("Zero-rated sales", doc.totals.zeroRatedSales);
        money("VAT-exempt sales", doc.totals.exemptSales);
        money("VAT", doc.totals.vat);
      } else {
        money("Non-VAT sales", doc.totals.nonVATSales);
      }
      money("Total amount due", doc.totals.total);
      sheet.appendChild(totals);
    } else {
      var cash = el("div", "to");
      function line2(key, value) {
        var box = el("div");
        box.appendChild(el("div", "k", key));
        box.appendChild(el("div", "v", value));
        cash.appendChild(box);
      }
      line2("Invoices settled", (doc.appliedTo || []).map(function (a) {
        return a.invoiceNumber + " (" + peso(a.amount) + ")";
      }).join(", ") || "—");
      line2("Received by", doc.paymentMeans || "—");
      line2("Tax withheld", peso(doc.taxWithheld));
      line2("Cash received", peso(doc.cashReceived));
      sheet.appendChild(cash);
    }

    if (doc.remarks) sheet.appendChild(el("p", "foot2", doc.remarks));
    var series = seriesFor(doc.seriesId);
    var foot = el("p", "foot2");
    if (series) {
      foot.appendChild(document.createTextNode(
        "Series " + series.first + " to " + series.last +
        (series.atpNumber ? " · Authority to Print " + series.atpNumber : "") +
        (series.atpDate ? " dated " + series.atpDate : "") +
        (series.printer ? " · printed by " + series.printer : "")));
    }
    sheet.appendChild(foot);
    host.appendChild(sheet);
  }

  function docHeading(doc) {
    var next = nextFor(doc.kind);
    if (next && next.title === doc.title && next.heading) return next.heading;
    return doc.title;
  }

  function formatTIN(digits) {
    var d = String(digits).replace(/[^0-9]/g, "");
    if (d.length < 9) return d;
    var head = d.slice(0, 3) + "-" + d.slice(3, 6) + "-" + d.slice(6, 9);
    return d.length === 9 ? head : head + "-" + d.slice(9);
  }

  function treatmentLabel(code) {
    var found = (state ? state.treatments : []).filter(function (t) { return t.code === code; });
    return found.length ? found[0].label : code;
  }

  function seriesFor(id) {
    var found = (state ? state.series : []).filter(function (s) { return s.series.id === id; });
    return found.length ? found[0].series : null;
  }

  /* ---------- books of accounts ---------- */

  function loadBooks() {
    var params = [];
    if (byId("books-from").value) params.push("from=" + encodeURIComponent(byId("books-from").value));
    if (byId("books-to").value) params.push("to=" + encodeURIComponent(byId("books-to").value));
    var query = params.length ? "?" + params.join("&") : "";
    return api("GET", "/api/books" + query).then(function (payload) {
      renderBooks(payload, query);
    }).catch(fail);
  }

  function renderBooks(payload, query) {
    var host = byId("books-out");
    clear(host);
    var period = payload.period;

    var counts = el("div", "counts");
    function count(label, value, className) {
      var box = el("div", "c" + (className ? " " + className : ""));
      box.appendChild(el("div", "n", value));
      box.appendChild(el("div", "l", label));
      counts.appendChild(box);
    }
    count("Invoices", period.invoices);
    count("Gross sales", peso(period.grossSales), "tool");
    if (state.seller.vatRegistered) count("Output VAT", peso(period.outputVAT));
    count("Collected", peso(period.collected));
    count("Tax withheld", peso(period.taxWithheld));
    count("Receivables open", peso(period.receivablesOpen));
    if (period.invoicesCancelled || period.receiptsCancelled) {
      count("Cancelled", period.invoicesCancelled + period.receiptsCancelled, "bad");
    }
    if (period.spoiled) count("Spoiled forms", period.spoiled, "bad");
    host.appendChild(counts);

    var balance = el("p", "balanced" + (period.trialBalance.balanced ? "" : " off"));
    balance.textContent = period.trialBalance.balanced
      ? "The postings balance: debits of " + peso(period.trialBalance.debits) +
        " against credits of " + peso(period.trialBalance.credits) +
        ". Sales go to the " + bookLabel(period.salesBook).toLowerCase() +
        "; collections go to the cash receipts book."
      : "OUT OF BALANCE by " + peso(period.trialBalance.debits) +
        " against " + peso(period.trialBalance.credits) +
        " — do not post this. It is a fault in the tool, not in what you typed.";
    host.appendChild(balance);

    if (period.percentageTaxApplies) {
      var pt = el("div", "breakdown-panel");
      pt.appendChild(el("h3", null, "Percentage tax, section 116"));
      var ptl = el("dl");
      ptl.appendChild(el("dt", null, period.percentageTaxRate + "% of what you invoiced in the window"));
      ptl.appendChild(el("dd", null, peso(period.percentageTaxOnSales)));
      ptl.appendChild(el("dt", null, period.percentageTaxRate + "% of what you collected in the window"));
      ptl.appendChild(el("dd", null, peso(period.percentageTaxOnReceipts)));
      pt.appendChild(ptl);
      pt.appendChild(el("p", "basis", period.percentageTaxNote));
      host.appendChild(pt);
    } else if (period.percentageTaxNote) {
      host.appendChild(el("p", "note", period.percentageTaxNote));
    }

    if (period.byMonth.length) {
      host.appendChild(el("h3", "sub", "Month by month, as the page is written"));
      host.appendChild(table(
        ["Month", "VATable", "Zero-rated", "Exempt", "Non-VAT", "Output VAT", "Total", "Collected", "Withheld"],
        period.byMonth.map(function (row) {
          return [row.month, peso(row.vatableSales), peso(row.zeroRatedSales), peso(row.exemptSales),
            peso(row.nonVATSales), peso(row.outputVAT), peso(row.total), peso(row.collected), peso(row.withheld)];
        }), 1));
    }

    if (period.byATC.length) {
      host.appendChild(el("h3", "sub", "By Alphanumeric Tax Code"));
      host.appendChild(table(
        ["Code", "What it covers", "Treatment", "Invoices", "Net of VAT", "VAT", "Total"],
        period.byATC.map(function (row) {
          return [row.atc, row.describes || "—", row.treatment ? treatmentLabel(row.treatment) : "—",
            String(row.count), peso(row.netOfVAT), peso(row.vat), peso(row.total)];
        }), 3));
    }

    if (payload.postings.length) {
      host.appendChild(el("h3", "sub", "The postings themselves"));
      host.appendChild(table(
        ["Date", "Book", "Document", "Account", "Debit", "Credit", "Particulars"],
        payload.postings.map(function (row) {
          return [row.date, bookLabel(row.book), row.label, row.account,
            isZero(row.debit) ? "" : peso(row.debit), isZero(row.credit) ? "" : peso(row.credit), row.particulars];
        }), 4));
    } else {
      host.appendChild(el("p", "empty", "Nothing was issued in this window."));
    }

    var downloads = byId("books-downloads");
    clear(downloads);
    [["sales-journal.csv", state.seller.vatRegistered ? "Sales journal" : "Sales, for the general journal"],
     ["cash-receipts-book.csv", "Cash receipts book"],
     ["general-journal.csv", "Double entry, every posting"]].forEach(function (pair) {
      var link = el("a", "btn ghost", pair[1]);
      link.href = "/api/books/" + pair[0] + query;
      downloads.appendChild(link);
    });
  }

  function bookLabel(code) {
    if (code === "sales-journal") return "Sales journal";
    if (code === "cash-receipts-book") return "Cash receipts book";
    if (code === "general-journal") return "General journal";
    return code;
  }

  /* table builds a read-only table; numericFrom is the first column index that
     should be right-aligned. */
  function table(headings, rows, numericFrom) {
    var wrap = el("div", "tablewrap");
    var node = el("table", "breakdown postings");
    var thead = el("thead");
    var headRow = el("tr");
    headings.forEach(function (title, index) {
      headRow.appendChild(el("th", index >= numericFrom ? "num" : null, title));
    });
    thead.appendChild(headRow);
    node.appendChild(thead);
    var tbody = el("tbody");
    rows.forEach(function (cells) {
      var row = el("tr");
      cells.forEach(function (value, index) {
        row.appendChild(el("td", index >= numericFrom ? "num mono" : null, value));
      });
      tbody.appendChild(row);
    });
    node.appendChild(tbody);
    wrap.appendChild(node);
    return wrap;
  }

  /* ---------- registration ---------- */

  function fillRegistration() {
    var seller = state.seller;
    byId("seller-name").value = seller.registeredName || "";
    byId("seller-style").value = seller.businessStyle || "";
    byId("seller-tin").value = seller.tin ? formatTIN(seller.tin) : "";
    byId("seller-branch").value = seller.branchCode || "";
    byId("seller-address").value = seller.address || "";
    byId("seller-activity").value = seller.registeredActivity || "";
    byId("seller-rdo").value = seller.revenueDistrictOffice || "";
    byId("seller-vat").checked = !!seller.vatRegistered;
    byId("seller-eight").checked = !!seller.eightPercentElected;
    byId("seller-vatrate").value = seller.vatRate;
    byId("seller-ptrate").value = seller.percentageTaxRate;
    byId("seller-threshold").value = seller.buyerDetailsThreshold;
    byId("seller-wh").value = seller.withholdingRate;

    byId("acct-receivable").value = state.accounts.receivable || "";
    byId("acct-income").value = state.accounts.serviceIncome || "";
    byId("acct-vat").value = state.accounts.outputVAT || "";
    byId("acct-cash").value = state.accounts.cash || "";
    byId("acct-wh").value = state.accounts.withholding || "";

    var locked = state.documents.length > 0;
    byId("seller-vat").disabled = locked;
    byId("seller-vat-locked").hidden = !locked;
  }

  function saveRegistration() {
    api("PUT", "/api/profile", {
      seller: {
        registeredName: byId("seller-name").value,
        businessStyle: byId("seller-style").value,
        tin: byId("seller-tin").value,
        branchCode: byId("seller-branch").value,
        address: byId("seller-address").value,
        registeredActivity: byId("seller-activity").value,
        revenueDistrictOffice: byId("seller-rdo").value,
        vatRegistered: byId("seller-vat").checked,
        eightPercentElected: byId("seller-eight").checked,
        vatRate: byId("seller-vatrate").value || "12",
        percentageTaxRate: byId("seller-ptrate").value || "0",
        buyerDetailsThreshold: byId("seller-threshold").value || "0",
        withholdingRate: byId("seller-wh").value || "0"
      },
      accounts: {
        receivable: byId("acct-receivable").value,
        serviceIncome: byId("acct-income").value,
        outputVAT: byId("acct-vat").value,
        cash: byId("acct-cash").value,
        withholding: byId("acct-wh").value
      }
    }).then(function (payload) {
      state = payload;
      flash("Registration saved. Every rate here is a default — " + state.defaults.verifyNote + ".", "ok");
      draw();
    }).catch(fail);
  }

  function renderATCs() {
    var body = byId("atc-table").querySelector("tbody");
    clear(body);
    byId("atc-empty").hidden = state.atcs.length > 0;
    state.atcs.forEach(function (entry) {
      var row = el("tr");
      row.appendChild(el("td", "mono", entry.code));
      row.appendChild(el("td", null, entry.describes));
      row.appendChild(el("td", null, treatmentLabel(entry.treatment)));
      row.appendChild(el("td", null, entry.note || "—"));
      var acts = el("td", "acts");
      var remove = el("button", "danger", "Remove");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "/api/atc?code=" + encodeURIComponent(entry.code)).then(function () {
          flash(entry.code + " removed.", "ok");
          return load();
        }).catch(fail);
      });
      acts.appendChild(remove);
      row.appendChild(acts);
      body.appendChild(row);
    });
  }

  function addATC() {
    api("PUT", "/api/atc", {
      code: byId("atc-code").value,
      describes: byId("atc-describes").value,
      treatment: byId("atc-treatment").value,
      note: ""
    }).then(function (saved) {
      flash(saved.code + " added. Check it against your Certificate of Registration before you issue under it.", "ok");
      byId("atc-code").value = "";
      byId("atc-describes").value = "";
      return load();
    }).catch(fail);
  }

  function renderSeries() {
    var host = byId("series-states");
    clear(host);
    if (!state.series.length) {
      host.appendChild(el("p", "empty",
        "No series registered. Nothing can be issued until one is: the numbers come out of an approved range."));
      return;
    }
    state.series.forEach(function (row) {
      var series = row.series;
      var sheet = el("div", "sheet");
      sheet.appendChild(el("h4", null, series.title + (series.prefix ? " · " + series.prefix : "")));
      sheet.appendChild(el("p", "where2",
        kindLabel(series.kind) + " · numbers " + series.first + " to " + series.last +
        (series.atpNumber ? " · Authority to Print " + series.atpNumber : "") +
        (series.atpDate ? " dated " + series.atpDate : "") +
        (series.validUntil ? " · valid until " + series.validUntil : "")));

      var dl = el("dl");
      function stat(key, value, className) {
        dl.appendChild(el("dt", null, key));
        dl.appendChild(el("dd", className, value));
      }
      stat("Issued", row.issued);
      stat("Cancelled", row.cancelled, row.cancelled ? "warn" : null);
      stat("Spoiled", row.spoiled, row.spoiled ? "warn" : null);
      stat("Left", row.remaining, row.exhausted ? "bad" : (row.low ? "warn" : null));
      stat("Next", row.nextLabel || "—", row.exhausted ? "bad" : null);
      sheet.appendChild(dl);

      if (row.expired) {
        sheet.appendChild(el("p", "gaps", "This series ran to " + series.validUntil +
          ". Nothing more will be issued from it."));
      }
      if (row.exhausted) {
        sheet.appendChild(el("p", "gaps", "Every number in this range has been used."));
      } else if (row.low) {
        sheet.appendChild(el("p", "gaps", "Only " + row.remaining +
          " numbers left. Apply for the next authority before you run out."));
      }
      if (row.gaps && row.gaps.length) {
        sheet.appendChild(el("p", "gaps", "Unaccounted-for numbers below the highest used: " +
          row.gaps.join(", ") + ". Record each one as issued or spoiled."));
      }

      if (!row.issued && !row.cancelled && !row.spoiled) {
        var acts = el("div", "acts");
        var remove = el("button", null, "Remove this range");
        remove.type = "button";
        remove.addEventListener("click", function () {
          api("DELETE", "/api/series?id=" + encodeURIComponent(series.id)).then(function () {
            flash("Range removed.", "ok");
            return load();
          }).catch(fail);
        });
        acts.appendChild(remove);
        sheet.appendChild(acts);
      }
      host.appendChild(sheet);
    });
  }

  function kindLabel(code) {
    var found = (state ? state.kinds : []).filter(function (k) { return k.code === code; });
    return found.length ? found[0].label : code;
  }

  function addSeries() {
    api("PUT", "/api/series", {
      kind: byId("ser-kind").value,
      title: byId("ser-title").value,
      prefix: byId("ser-prefix").value,
      first: Number(byId("ser-first").value || 0),
      last: Number(byId("ser-last").value || 0),
      digits: Number(byId("ser-digits").value || 0),
      atpNumber: byId("ser-atp").value,
      atpDate: byId("ser-atpdate").value || null,
      validUntil: byId("ser-valid").value || null,
      printer: byId("ser-printer").value,
      note: ""
    }).then(function (saved) {
      flash("Registered " + saved.title + " " + saved.first + " to " + saved.last + ".", "ok");
      byId("ser-first").value = "";
      byId("ser-last").value = "";
      byId("ser-atp").value = "";
      return load();
    }).catch(fail);
  }

  function spoil() {
    api("POST", "/api/spoil", {
      kind: byId("spoil-kind").value,
      number: Number(byId("spoil-number").value || 0),
      reason: byId("spoil-reason").value,
      on: null
    }).then(function (doc) {
      flash(doc.label + " recorded as spoiled. The number is accounted for and will not be issued.", "ok");
      byId("spoil-number").value = "";
      byId("spoil-reason").value = "";
      return load();
    }).catch(fail);
  }

  /* ---------- menus and wiring ---------- */

  function fillSelect(select, options, keep) {
    var previous = keep ? select.value : null;
    clear(select);
    options.forEach(function (option) {
      var node = el("option", null, option.label);
      node.value = option.value;
      select.appendChild(node);
    });
    if (previous) select.value = previous;
  }

  function fillMenus() {
    var codes = state.atcs.map(function (entry) {
      return { value: entry.code, label: entry.code + " — " + entry.describes };
    });
    if (!codes.length) codes = [{ value: "", label: "no codes registered — add them under Registration" }];
    fillSelect(byId("inv-atc"), codes, true);
    fillSelect(byId("rec-atc"), codes, true);

    var kinds = state.kinds.map(function (k) { return { value: k.code, label: k.label }; });
    fillSelect(byId("ser-kind"), kinds, true);
    fillSelect(byId("spoil-kind"), kinds, true);

    fillSelect(byId("atc-treatment"), state.treatments.map(function (t) {
      return { value: t.code, label: t.label };
    }), true);

    byId("inv-inclusive-wrap").hidden = !state.seller.vatRegistered;
    if (!state.seller.vatRegistered) byId("inv-inclusive").checked = false;
  }

  function fillQuarters() {
    var year = Number(state.today.slice(0, 4));
    var options = [{ value: "", label: "a window of my own" }];
    [year, year - 1].forEach(function (y) {
      [1, 2, 3, 4].forEach(function (q) {
        options.push({ value: y + "-" + q, label: "Q" + q + " " + y });
      });
    });
    fillSelect(byId("books-quarter"), options, true);
  }

  function applyQuarter() {
    var value = byId("books-quarter").value;
    if (!value) return;
    var bits = value.split("-");
    var year = Number(bits[0]), quarter = Number(bits[1]);
    var firstMonth = (quarter - 1) * 3 + 1;
    var lastMonth = firstMonth + 2;
    var lastDay = new Date(Date.UTC(year, lastMonth, 0)).getUTCDate();
    byId("books-from").value = year + "-" + pad(firstMonth) + "-01";
    byId("books-to").value = year + "-" + pad(lastMonth) + "-" + pad(lastDay);
    loadBooks();
  }

  function pad(n) { return n < 10 ? "0" + n : String(n); }

  /* The badge shows the number the next document will carry. It is drawn from
     the register as soon as state loads, so it is never stale while the form
     is still empty. */
  function renderBadges() {
    state.next.forEach(function (next) {
      var badge = byId(next.kind + "-next");
      if (!badge) return;
      badge.textContent = next.label || "no number";
      badge.className = next.label ? "nextnum" : "nextnum none";
    });
  }

  function draw() {
    renderStatus();
    renderBadges();
    fillMenus();
    renderLines();
    renderDocuments();
    renderATCs();
    renderSeries();
    fillRegistration();
  }

  function load() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      if (!byId("inv-date").value) byId("inv-date").value = state.today;
      if (!byId("rec-date").value) byId("rec-date").value = state.today;
      if (!byId("ser-title").value) byId("ser-title").value = state.kinds[0].defaultTitle;
      if (!byId("books-quarter").options.length) fillQuarters();
      draw();
    }).catch(fail);
  }

  function start() {
    var buttons = document.querySelectorAll(".tabs button");
    for (var i = 0; i < buttons.length; i++) {
      (function (button) {
        button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
      })(buttons[i]);
    }

    invoiceLines = [{ description: "", unit: "", qty: "1", unitPrice: "", treatment: "vatable" }];

    byId("inv-add-line").addEventListener("click", function () {
      invoiceLines.push(blankLine());
      renderLines();
      queueReview("invoice");
    });
    byId("inv-issue").addEventListener("click", function () { issue("invoice"); });
    byId("rec-issue").addEventListener("click", function () { issue("receipt"); });

    ["inv-date", "inv-atc", "inv-buyer-name", "inv-buyer-style", "inv-buyer-tin", "inv-buyer-address",
      "inv-buyer-vat", "inv-inclusive", "inv-reference", "inv-remarks", "inv-replaces"].forEach(function (id) {
      var node = byId(id);
      node.addEventListener("input", function () { queueReview("invoice"); });
      node.addEventListener("change", function () { queueReview("invoice"); });
    });
    ["rec-date", "rec-atc", "rec-withheld", "rec-means", "rec-remarks"].forEach(function (id) {
      var node = byId(id);
      node.addEventListener("input", function () { queueReview("receipt"); });
      node.addEventListener("change", function () { queueReview("receipt"); });
    });

    byId("doc-kind").addEventListener("change", renderDocuments);
    byId("doc-status").addEventListener("change", renderDocuments);
    byId("spoil-go").addEventListener("click", spoil);

    byId("books-from").addEventListener("change", loadBooks);
    byId("books-to").addEventListener("change", loadBooks);
    byId("books-quarter").addEventListener("change", applyQuarter);

    byId("seller-save").addEventListener("click", saveRegistration);
    byId("atc-add").addEventListener("click", addATC);
    byId("ser-add").addEventListener("click", addSeries);

    load().then(function () { return review("invoice"); });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", start);
  } else {
    start();
  }
})();
