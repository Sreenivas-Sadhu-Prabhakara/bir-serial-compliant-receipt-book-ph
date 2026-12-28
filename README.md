# BIR Serial-Compliant Receipt Book (PH)

A free, single-binary receipt book for Philippine trucking, 3PL and courier businesses. It issues **invoices, official receipts, delivery receipts and billing statements** strictly in order from the number ranges on your **Authority to Print**, accounts for every serial as issued, void or spoiled, reports the gaps, tracks the **creditable withholding** customers deduct and the **BIR Form 2307** certificates they still owe, and produces the **sales and collection summary**, the sales and cash receipts journals, and an **e-invoicing data export**.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/bir-serial-compliant-receipt-book-ph/>

## What it does

- **Number series (ATP ranges).** One range per document type per ATP: ATP number, date, first and last serial, optional validity. Ranges of one type cannot overlap. A control sheet per range shows issued, void, spoiled, serials left, the next serial, and every **gap** (unused serial below the highest used) by number. Warns when a range is running low (50 left by default).
- **Issue in order.** The next serial is taken automatically from the earliest open range. A leaf filled in by hand can be recorded with its own serial. Every document must be dated on or after its ATP date (and within a validity you entered) and in date order with the serials either side of it.
- **Four documents.**
  - *Invoice* (title as on your ATP form, "SERVICE INVOICE" by default): lines with quantity to three decimals, VATable / VAT-exempt / zero-rated treatment, prices with or without VAT; VAT shown separately. Buyer name, address and TIN required at or above a threshold you set, or whenever the buyer is VAT-registered. For an invoice dated from 16 October 2026 you say whether the customer withholds tax; if yes, it prints "Less: Creditable Withholding Tax" at the rate they give you, and the net amount payable.
  - *Official receipt*: applies cash and tax withheld to one or more invoices; refuses over-settlement; shows the expected withholding beside the actual.
  - *Delivery receipt*: consignee, items and quantities, plate number, driver, origin and destination.
  - *Billing statement*: the open balance of each listed invoice and the total due.
- **Void and spoil, never delete.** Voiding keeps the serial and records the reason and date. An invoice paid by a live receipt cannot be voided until the receipt is. Unused torn or lost leaves are recorded as spoiled.
- **Withholding and 2307s.** Per receipt, the CWT withheld; mark the customer's Form 2307 received. The summary lists withholding still uncovered by a 2307, by quarter and customer.
- **Summary and exports.** For any period: counts and serial ranges per type, VATable sales, output VAT, exempt, zero-rated and non-VAT sales, cash collected, tax withheld, by month; unpaid invoices with days outstanding. Downloads: sales journal CSV, cash receipts journal CSV, e-invoicing JSON.
- **Printable documents** with the seller's registered name, TIN and branch code, address, VAT status, document title and serial, buyer, lines, VAT breakdown, ATP number and date, and the approved range.

## Who it's for

Trucking operators, 3PL providers, couriers and forwarders registered with the BIR who issue documents from ATP-printed booklets or loose-leaf forms and want the controls a paper book cannot give.

## The named rules it implements

| Rule | Instrument | In the tool |
|---|---|---|
| Receipts and invoices printed only under authority from the Commissioner | National Internal Revenue Code (NIRC), s. 238; Authority to Print applied for on BIR Form 1906 | Every serial belongs to an entered range with its ATP number and date; nothing dated before the ATP date |
| An invoice issued for each sale of goods or services | NIRC s. 237, as amended by RA 11976 | Consecutive serials; void and spoiled serials retained; gaps reported |
| Invoice as the primary document; official receipt supplementary | Ease of Paying Taxes (EOPT) Act, RA 11976 | Sales counted from invoices only; OR, DR and billing statement printed as supplementary documents |
| VAT shown separately; VATable, exempt and zero-rated sales shown apart; buyer's information | NIRC s. 113, as amended by RA 11976 | Breakdown on every invoice; buyer details enforced from a configurable threshold or for VAT-registered buyers |
| 12% VAT on sale of services | NIRC s. 108 | Default VAT rate, editable |
| Electronic invoicing and sales reporting (EIS) | NIRC s. 237-A | Field-per-element JSON export of invoices and receipts — not the EIS transmission schema |
| Creditable withholding tax shown as a separate item on the invoice, for a sale subject to it, on invoices dated from **16 October 2026** | RR 6-2026, published 1 October 2026 ([Grant Thornton, 21 October 2026](https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/bir-requires-creditable-withholding-tax-to-be-shown-separately-on-invoices/)); RMC 112-2026 ([SunStar, 3 November 2026](https://www.sunstar.com.ph/cebu/tell-it-to-sunstar-bir-clarifies-the-presentation-of-creditable-withholding-tax-cwt-in-sales-invoices-and-provides-transitory-compliance-guidelines); [Conventus Law, 11 November 2026](https://conventuslaw.com/report/philippines-bir-clarifies-rules-on-separate-presentation-of-cwt-in-invoices/)) | The invoice asks yes or no and the rate, and prints "Less: Creditable Withholding Tax" and the net amount payable; both are in the sales journal and the e-invoicing export |
| Certificate of creditable tax withheld at source | BIR Form 2307 | CWT per receipt; 2307s still owed by quarter and customer |

Rates and thresholds that are not fixed above are parameters, labelled "check current rules" in the interface: VAT rate (12%), buyer-information threshold (₱1,000), withholding rate offered when a customer withholds (2% of the VAT-exclusive amount), low-water mark (50 serials).

## Install and run

Go 1.25 or later; standard library only.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/bir-serial-compliant-receipt-book-ph
cd bir-serial-compliant-receipt-book-ph
go build -o receipt-book .
./receipt-book                                   # http://127.0.0.1:8080/
./receipt-book -addr 127.0.0.1:8154 -data ~/receipt-book.json
```

Then: *Business & rates* → your registered name, TIN and address; *Number series (ATP)* → your ranges; *Issue a document*.

Checks:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
```

Layout: `internal/receipts/` is the pure domain (money, series, documents, VAT, withholding, summary, exports) with its tests; `server.go` / `store.go` are the stdlib HTTP API and the JSON data file (atomic write, mode 0600); `web/` is the embedded interface; `docs/` is the GitHub Pages explainer.

Books saved before 22 December 2026 open unchanged. Their invoices print as they were issued; one dated from 16 October 2026 shows a note on screen that it does not say whether the customer withholds. The sales journal CSV has one new last column, `less_creditable_withholding_tax`, filled only for invoices that print the line and blank for the rest.

Data stays on your machine in one JSON file. The tool makes no outbound network connection.

## Scope and accuracy — what it does not do

- **Not BIR-accredited.** It is not a registered computerised accounting system, POS, or e-invoicing system, and holds no BIR permit or acknowledgement. If documents generated by software are your invoices of record, that system must itself be registered with the BIR (check current rules). Used as intended, it is the controlled register and print source for documents on your ATP-printed forms.
- **No EIS transmission.** The e-invoicing export holds every data element in its own field, with exact decimal amounts, in this tool's own layout (`openmsme-eis-ready/1`). It is not the BIR EIS JSON schema; map it to the current EIS technical specification before any submission. Nothing is sent to any government system.
- **One branch per data file.** Serial uniqueness is per document type within one book. Run a separate data file (`-data`) per branch with its own ATPs.
- **Whether supplementary documents need an ATP** under the current rules is for you to confirm; a range may be entered without an ATP number and is flagged as such.
- **ATP validity** is not assumed; enter an end date only if your ATP states one.
- **Withholding rate.** The rate in *Business & rates* is a starting value; your customer tells you the one that applies. One rate covers the whole sale without VAT: bill parts withheld at different rates, or not at all, on separate invoices. The invoice shows what is to be withheld; the official receipt records what the customer actually withheld. The tool does not prepare Form 2307, 2550Q or any return, and does not compute income tax.
- **Buyer threshold and VAT rate** are editable defaults, not rulings. TINs are checked for shape (9 digits plus a 3- or 5-digit branch code), not validity.
- **A customer who turns out to withhold after the invoice went out.** The seller corrects it with a credit memo, not by changing the invoice (RMC 112-2026, as summarised by [Conventus Law, 11 November 2026](https://conventuslaw.com/report/philippines-bir-clarifies-rules-on-separate-presentation-of-cwt-in-invoices/)). This tool does not issue credit memos.
- **No discounts, credit or debit memos, foreign currency, or advance payments** not tied to an invoice. Senior citizen / PWD discounts are handled by a separate Open MSME tool.
- **No books of accounts registration.** The CSV journals are working papers to support your registered books, not a substitute for them.

Confirm every rate and requirement with your accountant or Revenue District Office.

## Licence

MIT. See [LICENSE](LICENSE).
