# GST Inverted-Duty Refund (Rule 89(5)) Calculator & RFD-01 Pack

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): open-source tools for micro and small businesses in India and the Philippines.

## What it does

When the GST on your inputs is higher than the GST on what you sell, credit piles up in the electronic credit ledger. Section 54(3) lets you claim it back. This tool:

- works out the **maximum refund under rule 89(5)** using the formula that applies to the claim's dates. The formula changed on 1 November 2026. For months before that day filed on or after it, which formula applies is **not settled**: the tool shows both results and asks you to choose;
- shows, for every inward document, whether it counts in Net ITC and why not (blocked under section 17(5), credit taken outside the period, input services availed before 1 November 2026, capital goods before 1 April 2027);
- caps the refund at the **least of three**: the formula amount, the ledger at the end of the period, and the ledger on the filing day;
- splits the debit by head as **rule 89(3)** orders it, and warns for any head under Rs 1,000;
- lays out **Statement 1** and **Statement 1A** following the headings of the RFD-01 substituted from 1 December 2026, as CSV and print (a working layout, see below);
- keeps an **append-only record** of each filed claim: acknowledgement, deficiency memo, provisional order, final order, money received, with corrections as new entries.

The pack is stamped **DRAFT**, and cannot be recorded as filed, until the figures have no errors, the formula is chosen where unsettled, and you have ticked the facts the figures cannot show.

## Who it is for

MSMEs in textiles, footwear, fertiliser, EV, utensils and other trades whose inputs are taxed above their output, and the accountants who prepare their refund claims.

## The named rules it implements

| Rule | What the tool does | Source (checked 29 Dec 2026) |
| --- | --- | --- |
| CGST Rule 89(5) as substituted from 1 Nov 2026 | (turnover of inverted-rated supply x Net ITC / adjusted total turnover) - tax payable on that supply. Net ITC = inputs + input services availed on or after 1 Nov 2026 + capital goods attributable to the period | [Notification 05/2026-CT, 26 Oct 2026, para 19(vi)](https://taxguru.in/wp-content/uploads/2026/10/central-tax-notification-no-05-2026-gst-rules-amended-for-2026-27.pdf); [CBIC rule 89 text](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter10/rule89_v1.00.html) |
| CGST Rule 89(5), 5 Jul 2022 to 31 Oct 2026 | (turnover x Net ITC / ATT) - tax payable x (Net ITC / ITC on inputs and input services); Net ITC = inputs only | [Dhruva Advisors, 57th GST Council note, Nov 2026](https://www.dhruvaadvisors.com/wp-content/uploads/2026/11/57th-GST-Council-Meeting.pdf) |
| Which formula for months before Nov 2026 filed after | **Not settled**: both shown, the operator chooses "by filing date" or "by period". In 2022 the Board applied the then-new formula to applications filed on or after its start date | [Circular 181/13/2022-GST, 10 Nov 2022](https://gstcouncil.gov.in/sites/default/files/2024-06/cir-181-13-2022-cgst.pdf) |
| Rule 89(4)(G), from 1 Apr 2027 | Capital goods: 1/60 x eligible credit x months of the 60 from availment within the period, less reversals; only credit availed on or after 1 Apr 2027 | Notification 05/2026-CT, para 19(v) |
| Rule 89(3) as substituted | Debit IGST first, then CGST and SGST equally; a shortfall in one is taken from the other | Notification 05/2026-CT, para 19(iv) |
| Least of three amounts | Formula amount, ledger at end of the period, ledger on the filing day | [Circular 125/44/2019-GST, para 37](https://gstcouncil.gov.in/sites/default/files/2024-06/circular-cgst-125.pdf) |
| Section 54(14) | No refund under Rs 1,000, applied per tax head: warned per head | Circular 125/44/2019-GST, para 60 |
| One financial year, chronological filing | A claim cannot span financial years; a later period already filed is flagged | Circular 125/44/2019-GST, para 8 |
| Same goods at different rates over time | Not refundable; flagged where an input and an output share an HSN heading | [Circular 135/05/2020 para 3.2, as substituted by Circular 173/05/2022-GST](https://gstcouncil.gov.in/sites/default/files/2024-06/cir-173-05-2022-cgst.pdf) |
| Rate slabs from 22 Sep 2025 | Nil, 0.25%, 1.5%, 3%, 5%, 18%, 40% accepted; 12%, 28% or any other rate needs its rate notification typed on the line. Before that date: nil, 0.25%, 3%, 5%, 12%, 18%, 28% | [Rate rationalisation summary](https://www.simpletaxindia.net/2026/12/next-gen-gst-20-december-2026-process.html) (secondary source) |
| Rules 90(2), 90(3A) | Acknowledgement or deficiency memo within 10 days (15 before 1 Nov 2026); otherwise deemed acknowledged | Notification 05/2026-CT, para 20 |
| FORM GST RFD-01 from 1 Dec 2026 | Statement 1 and Statement 1A headings for the working layout | Notification 05/2026-CT, para 58 |
| Section 54(1) time limit | 2 years from the relevant date (the GSTR-3B due date you type) — **editable, check current rules** | not sourced |
| Section 54(7) | Final order 60 days from filing — **editable, check current rules** | not sourced |

Every dated rule is in one file, `internal/refund/rules.go`. The Statement layout is in one file, `internal/refund/statements.go`.

## Install and run

```sh
git clone https://github.com/sreenivas-sadhu-prabhakara/gst-inverted-duty-refund-rule-89
cd gst-inverted-duty-refund-rule-89
go build
./gst-inverted-duty-refund-rule-89            # http://127.0.0.1:8080
./gst-inverted-duty-refund-rule-89 -addr 127.0.0.1:9000 -data ~/refunds.json
```

Go 1.25 or later, standard library only. Tests: `go test ./...`.

The data file holds supplier GSTINs, invoice numbers and your tax figures. It is written with owner-only permissions (0600): only your user account on this machine (and an administrator) can read it. No GSTIN or ARN goes into a downloaded file's name. The tool makes no network connection.

## Scope and accuracy

- **Statement 1 and 1A are this tool's working layout.** The headings follow the Gazette text of the new RFD-01; the portal's own fields, order and the column numbering of Statement 1A were not checked. Check every column against the form on the portal before filing. Column 5 of Statement 1 is filled on the TOTAL row only; how the portal fills it per head was not checked.
- **Declaration A** of the new RFD-01 still asks you to declare that the claim excludes credit on input services, while the new rule 89(5) counts eligible input services. The tool flags this; it does not resolve it.
- **"Availed on"** is taken as the day the GSTR-3B claiming the credit was filed. Where a return for October 2026 (or March 2027 for capital goods) was filed after the cut-off date, the tool counts the credit and warns that the rule does not say how such a case is treated.
- Capital goods months are counted from the return period in which the credit was taken.
- Tax on outward lines is value x rate, rounded half up to the paisa per line; invoice-level rounding on your own invoices may differ by paise. The refund is worked exactly and rounded down to the paisa.
- Not handled: cess, Statement 1B (0.1% / 0.05% supplies to merchant exporters), Annexure 3, the declarations, interest on delayed refunds, revalidation of payment orders, and the list of goods notified as excluded from refund (you confirm it).
- It does not file anything and does not make a claim admissible. It is not tax advice.
