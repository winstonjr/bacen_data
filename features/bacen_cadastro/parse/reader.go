package parse

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	xlsreader "github.com/sergrom/xls-reader"
	"github.com/xuri/excelize/v2"
)

// Sheet is one worksheet as rows of cell strings. Numbers are written without
// a trailing ".0" and dates are left as Excel serial numbers in both formats,
// so .xls and .xlsx files read the same way.
type Sheet struct {
	Name string
	Rows [][]string
}

// Workbook is the single spreadsheet found in a Unicad ZIP.
type Workbook struct {
	Entry        string // name of the spreadsheet inside the ZIP
	Sheets       []Sheet
	ExtraEntries int // other ZIP entries, ignored (nested ZIPs in 2008 files)
}

// maxEntryBytes caps a decompressed spreadsheet (the largest real one is ~3 MB).
const maxEntryBytes = 64 << 20

// ErrNoSpreadsheet means the ZIP holds no .xls/.xlsx, or more than one (K15).
var ErrNoSpreadsheet = errors.New("zip must contain exactly one .xls or .xlsx")

// ReadZip opens a Unicad ZIP and reads its only spreadsheet. Other entries
// (nested ZIPs seen in 2008 files) are ignored and counted; the caller warns.
func ReadZip(b []byte) (*Workbook, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	var sheet *zip.File
	extra := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".xls", ".xlsx":
			if sheet != nil {
				return nil, fmt.Errorf("%w: found %s and %s", ErrNoSpreadsheet, sheet.Name, f.Name)
			}
			sheet = f
		default:
			extra++
		}
	}
	if sheet == nil {
		return nil, fmt.Errorf("%w: found none in %d entries", ErrNoSpreadsheet, len(zr.File))
	}
	data, err := readEntry(sheet)
	if err != nil {
		return nil, err
	}
	sheets, err := ReadSpreadsheet(sheet.Name, data)
	if err != nil {
		return nil, err
	}
	return &Workbook{Entry: sheet.Name, Sheets: sheets, ExtraEntries: extra}, nil
}

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", f.Name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxEntryBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name, err)
	}
	if len(data) > maxEntryBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", f.Name, maxEntryBytes)
	}
	return data, nil
}

// ReadSpreadsheet reads every sheet of an .xls or .xlsx file, chosen by name.
func ReadSpreadsheet(name string, data []byte) ([]Sheet, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".xls":
		return readXLS(data)
	case ".xlsx":
		return readXLSX(data)
	}
	return nil, fmt.Errorf("%s: not a spreadsheet", name)
}

func readXLS(data []byte) (sheets []Sheet, err error) {
	defer func() { // a malformed BIFF stream must not take the process down
		if r := recover(); r != nil {
			sheets, err = nil, fmt.Errorf("read xls: panic: %v", r)
		}
	}()
	wb, err := xlsreader.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read xls: %w", err)
	}
	for _, s := range wb.Sheets {
		sheets = append(sheets, Sheet{Name: s.Name, Rows: s.Rows()})
	}
	return sheets, nil
}

func readXLSX(data []byte) (sheets []Sheet, err error) {
	defer func() {
		if r := recover(); r != nil {
			sheets, err = nil, fmt.Errorf("read xlsx: panic: %v", r)
		}
	}()
	// Raw values: numbers as stored ("5717134", not "5,717,134") and dates as
	// serials, matching what the .xls reader returns.
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("read xlsx: %w", err)
	}
	defer f.Close()
	for _, name := range f.GetSheetList() {
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, fmt.Errorf("read xlsx sheet %s: %w", name, err)
		}
		sheets = append(sheets, Sheet{Name: name, Rows: rows})
	}
	return sheets, nil
}
