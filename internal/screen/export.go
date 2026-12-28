package screen

import (
	"encoding/csv"
	"fmt"
	"os"
)

func WriteCSV(path string, rows []Row, parcelJoin, history bool, reportYear int) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("export csv: %w", err)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	if err := w.Write(Header(parcelJoin, history, reportYear)); err != nil {
		return err
	}
	for _, row := range rows {
		if err := w.Write(row.Values(parcelJoin, history)); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
