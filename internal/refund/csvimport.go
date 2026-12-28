package refund

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// InwardColumns and OutwardColumns are the CSV headers the import reads.
// Columns may come in any order; unknown columns are refused so a typo in
// a header does not silently drop a whole column of figures.
var (
	InwardColumns = []string{"category", "supplier_gstin", "supplier_name", "doc_type", "doc_no", "doc_date", "port_code", "hsn",
		"rate", "rate_notification", "taxable_value", "igst", "cgst", "sgst", "blocked_17_5", "availed_period", "availed_on", "gstr2b_period",
		"reversal_igst", "reversal_cgst", "reversal_sgst"}
	OutwardColumns = []string{"doc_type", "doc_no", "doc_date", "hsn", "taxable_value", "rate", "rate_notification", "inter_state"}
)

func readTable(raw []byte, allowed []string, required []string) ([]map[string]string, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("the file is empty")
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("could not read the header row: %w", err)
	}
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	seen := map[string]bool{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		head[i] = h
		if !ok[h] {
			return nil, fmt.Errorf("column %q is not one this import reads (expected: %s)", h, strings.Join(allowed, ", "))
		}
		if seen[h] {
			return nil, fmt.Errorf("column %q appears twice", h)
		}
		seen[h] = true
	}
	for _, q := range required {
		if !seen[q] {
			return nil, fmt.Errorf("column %q is missing", q)
		}
	}
	var rows []map[string]string
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", line, err)
		}
		row := map[string]string{"_line": fmt.Sprint(line)}
		blank := true
		for i, v := range rec {
			row[head[i]] = v
			if strings.TrimSpace(v) != "" {
				blank = false
			}
		}
		if !blank {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("the file has a header but no rows")
	}
	return rows, nil
}

// ImportInward reads inward lines. Either every row is good and all are
// returned, or nothing is returned and every bad row is named.
func ImportInward(raw []byte) ([]Inward, error) {
	rows, err := readTable(raw, InwardColumns, []string{"category", "doc_no", "doc_date", "rate", "taxable_value", "availed_period"})
	if err != nil {
		return nil, err
	}
	var out []Inward
	var bad []string
	for _, row := range rows {
		in := InwardInput{Category: row["category"], SupplierGSTIN: row["supplier_gstin"], SupplierName: row["supplier_name"],
			DocType: row["doc_type"], DocNo: row["doc_no"], DocDate: row["doc_date"], PortCode: row["port_code"], HSN: row["hsn"],
			Rate: row["rate"], RateNotification: row["rate_notification"], Taxable: row["taxable_value"],
			IGST: row["igst"], CGST: row["cgst"], SGST: row["sgst"], Blocked: row["blocked_17_5"],
			AvailedPeriod: row["availed_period"], AvailedOn: row["availed_on"], GSTR2BPeriod: row["gstr2b_period"],
			RevIGST: row["reversal_igst"], RevCGST: row["reversal_cgst"], RevSGST: row["reversal_sgst"]}
		line, err := in.Parse()
		if err != nil {
			bad = append(bad, fmt.Sprintf("row %s: %v", row["_line"], err))
			continue
		}
		out = append(out, line)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("nothing was imported; fix these rows and import again:\n%s", strings.Join(bad, "\n"))
	}
	return out, nil
}

// ImportOutward reads outward lines, all or nothing.
func ImportOutward(raw []byte) ([]Outward, error) {
	rows, err := readTable(raw, OutwardColumns, []string{"doc_no", "doc_date", "taxable_value", "rate"})
	if err != nil {
		return nil, err
	}
	var out []Outward
	var bad []string
	for _, row := range rows {
		o := OutwardInput{DocType: row["doc_type"], DocNo: row["doc_no"], DocDate: row["doc_date"], HSN: row["hsn"],
			Taxable: row["taxable_value"], Rate: row["rate"], RateNotification: row["rate_notification"], InterState: row["inter_state"]}
		line, err := o.Parse()
		if err != nil {
			bad = append(bad, fmt.Sprintf("row %s: %v", row["_line"], err))
			continue
		}
		out = append(out, line)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("nothing was imported; fix these rows and import again:\n%s", strings.Join(bad, "\n"))
	}
	return out, nil
}
