package postgresql

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stepport/stepport-go"
)

// Resolve columns once, even for an empty SELECT. Compare cells in name order
// so diagnostics are independent of Go map iteration and SQL projection order.
func (d projection) positions(fields []pgconn.FieldDescription) ([]int, error) {
	if len(fields) != len(d.names) {
		return nil, errors.New("invalid columns")
	}
	positions := make([]int, len(fields))
	seen := make(map[string]bool, len(fields))
	for i, field := range fields {
		j, ok := slices.BinarySearch(d.names, field.Name)
		if !ok || seen[field.Name] || field.DataTypeOID != d.Columns[field.Name].resultOID() || field.Format != pgx.TextFormatCode {
			return nil, errors.New("invalid columns")
		}
		positions[j] = i
		seen[field.Name] = true
	}
	return positions, nil
}

// Frame each canonical cell by length. Counting complete rows preserves
// duplicates without searching all permutations or relying on a digest.
func rowKey(values []string) string {
	var key []byte
	for _, s := range values {
		key = binary.AppendUvarint(key, uint64(len(s)))
		key = append(key, s...)
	}
	return string(key)
}

func (d projection) compareRows(ctx context.Context, rows pgx.Rows, want expectedResult, snapshot []any) (err error) {
	defer func() {
		rows.Close()
		// A late error always invalidates the sample, including an otherwise
		// exact prefix or an apparently empty result.
		if streamErr := rows.Err(); streamErr != nil || ctx.Err() != nil {
			err = readFailure(ctx, streamErr)
		}
	}()
	positions, err := d.positions(rows.FieldDescriptions())
	if err != nil {
		return err
	}
	counts := make(map[string]int)
	var mismatch error
	count, remaining := 0, d.MaxBytes
	for rows.Next() {
		if ctx.Err() != nil {
			return readFailure(ctx, ctx.Err())
		}
		count++
		if count > d.MaxRows {
			return errors.New("row limit")
		}
		raw := rows.RawValues()
		if len(raw) != len(positions) {
			return errors.New("invalid columns")
		}
		cells := make([]string, len(positions))
		var row map[string]any
		if count <= len(snapshot) {
			row = make(map[string]any, len(positions))
			snapshot[count-1] = row
		}
		for j, index := range positions {
			name := d.names[j]
			remaining -= len(raw[index])
			if remaining < 0 {
				return errors.New("byte limit")
			}
			key, value, ok := d.Columns[name].actualCell(raw[index], slices.Contains(d.Nullable, name))
			if !ok {
				return fmt.Errorf("invalid value at row %d column %s", count, name)
			}
			if row != nil {
				row[name] = value
			}
			if want.ordered && count <= len(want.rows) && mismatch == nil && key != want.rows[count-1][j] {
				mismatch = fmt.Errorf("mismatch at row %d column %s", count, name)
			}
			cells[j] = key
		}
		if !want.ordered {
			counts[rowKey(cells)]++
		}
	}
	// Only differences in complete, well-typed results are retryable.
	// A stream error replaces the difference, and a joined cleanup failure
	// is never a direct Pending result.
	switch {
	case count < len(want.rows):
		return stepport.Pending(errors.New("missing rows"))
	case count > len(want.rows):
		return stepport.Pending(errors.New("extra rows"))
	case want.ordered:
		return stepport.Pending(mismatch)
	}
	for i, row := range want.rows {
		if ctx.Err() != nil {
			return readFailure(ctx, ctx.Err())
		}
		key := rowKey(row)
		counts[key]--
		if counts[key] < 0 {
			return stepport.Pending(fmt.Errorf("mismatch at row %d", i+1))
		}
	}
	return nil
}
