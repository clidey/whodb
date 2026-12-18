/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package cmd

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	dbmgr "github.com/clidey/whodb/cli/internal/database"
	"github.com/clidey/whodb/cli/pkg/analytics"
	"github.com/clidey/whodb/cli/pkg/output"
	"github.com/clidey/whodb/core/src/common"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/spf13/cobra"
)

var (
	exportConnection string
	exportSchema     string
	exportTable      string
	exportQuery      string
	exportFormat     string
	exportOutput     string
	exportDelimiter  string
	exportQuiet      bool
	exportStream     bool
)

var exportCmd = &cobra.Command{
	Use:           "export",
	Short:         "Export data to CSV or Excel",
	SilenceUsage:  true,
	SilenceErrors: true,
	Long: `Export table data or query results to CSV or Excel format.

You can export either:
  - An entire table using --table
  - Query results using --query

The output format is determined by:
  1. The --format flag (csv or excel)
  2. The file extension of --output (.csv or .xlsx)
  3. Default: csv

Streaming:
  Use --stream with CSV output to write large exports incrementally.`,
	Example: `  # Export a table to CSV
  whodb export --connection mydb --table users --output users.csv

  # Export to Excel
  whodb export --connection mydb --table users --output users.xlsx

  # Export query results
  whodb export --connection mydb --query "SELECT * FROM users WHERE active = true" --output active_users.csv

  # Custom CSV delimiter
  whodb export --connection mydb --table users --output users.csv --delimiter ";"

  # Stream a large query export directly to CSV
  whodb export --connection mydb --query "SELECT * FROM events" --output events.csv --stream

  # Specify schema
  whodb export --connection mydb --schema public --table users --output users.csv`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		startTime := time.Now()

		if exportTable == "" && exportQuery == "" {
			return fmt.Errorf("either --table or --query is required")
		}
		if exportTable != "" && exportQuery != "" {
			return fmt.Errorf("cannot use both --table and --query")
		}
		if exportOutput == "" {
			return fmt.Errorf("--output is required")
		}

		out := output.New(output.WithQuiet(exportQuiet))

		mgr, err := dbmgr.NewManager()
		if err != nil {
			return fmt.Errorf("cannot initialize database manager: %w", err)
		}

		var conn *dbmgr.Connection
		if exportConnection != "" {
			conn, _, err = mgr.ResolveConnection(exportConnection)
			if err != nil {
				return err
			}
		} else {
			conns := mgr.ListAvailableConnections()
			if len(conns) == 0 {
				return fmt.Errorf("no connections available. Create one first:\n  whodb connect --type postgres --host localhost --user myuser --database mydb --name myconn")
			}
			conn, err = selectConnection(cmd, conns)
			if err != nil {
				return err
			}
			out.Info("Using connection: %s", conn.Name)
		}

		var spinner *output.Spinner
		if !exportQuiet {
			spinner = output.NewSpinner(fmt.Sprintf("Connecting to %s...", conn.Type))
			spinner.Start()
		}
		if err := mgr.Connect(conn); err != nil {
			if spinner != nil {
				spinner.StopWithError("Connection failed")
			}
			return fmt.Errorf("cannot connect to database: %w", err)
		}
		if spinner != nil {
			spinner.Stop()
		}
		defer mgr.Disconnect()

		// Determine export format
		format := exportFormat
		if format == "" {
			ext := strings.ToLower(filepath.Ext(exportOutput))
			switch ext {
			case ".xlsx", ".xls":
				format = "excel"
			default:
				format = "csv"
			}
		}

		if format != "csv" && format != "excel" {
			return fmt.Errorf("unsupported format %q (use csv or excel)", format)
		}
		if exportStream && format != "csv" {
			return fmt.Errorf("streaming export only supports csv format")
		}

		// Get schema
		schema := exportSchema
		if exportTable != "" {
			resolvedSchema, err := mgr.ResolveSnapshotSchema(conn, exportSchema)
			if err == nil {
				schema = resolvedSchema
			}
		}
		if schema != "" && exportSchema == "" && exportTable != "" && !exportQuiet {
			out.Info("Using schema: %s", schema)
		}

		if !exportQuiet {
			if exportTable != "" {
				spinner = output.NewSpinner(fmt.Sprintf("Exporting table %s...", exportTable))
			} else {
				spinner = output.NewSpinner("Exporting query results...")
			}
			spinner.Start()
		}

		var exportErr error
		if exportTable != "" {
			if exportStream {
				exportErr = exportTableToCSVStream(mgr, schema, exportTable, exportOutput, exportDelimiter)
			} else {
				if format == "excel" {
					exportErr = mgr.ExportToExcel(schema, exportTable, exportOutput)
				} else {
					delimiter := exportDelimiter
					if delimiter == "" {
						delimiter = ","
					}
					exportErr = mgr.ExportToCSV(schema, exportTable, exportOutput, delimiter)
				}
			}
		} else {
			if exportStream {
				exportErr = exportQueryToCSVStream(ctx, mgr, exportQuery, exportOutput, exportDelimiter)
			} else {
				result, err := mgr.ExecuteQuery(exportQuery)
				if err != nil {
					if spinner != nil {
						spinner.StopWithError("Query failed")
					}
					return fmt.Errorf("query failed: %w", err)
				}

				if format == "excel" {
					exportErr = mgr.ExportResultsToExcel(result, exportOutput)
				} else {
					delimiter := exportDelimiter
					if delimiter == "" {
						delimiter = ","
					}
					exportErr = mgr.ExportResultsToCSV(result, exportOutput, delimiter)
				}
			}
		}

		if exportErr != nil {
			if spinner != nil {
				spinner.StopWithError("Export failed")
			}
			return fmt.Errorf("export failed: %w", exportErr)
		}

		// Track export (row count is not always available, use -1 when unknown)
		analytics.TrackExport(ctx, conn.Type, format, -1, time.Since(startTime).Milliseconds())

		if spinner != nil {
			spinner.StopWithSuccess("Export complete")
		}
		out.Success("Exported to %s", exportOutput)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(exportCmd)

	exportCmd.Flags().StringVarP(&exportConnection, "connection", "c", "", "connection name to use")
	exportCmd.Flags().StringVarP(&exportSchema, "schema", "s", "", "schema containing the table")
	exportCmd.Flags().StringVarP(&exportTable, "table", "t", "", "table to export")
	exportCmd.Flags().StringVarP(&exportQuery, "query", "Q", "", "SQL query to export results from")
	exportCmd.Flags().StringVarP(&exportFormat, "format", "f", "", "output format: csv or excel (default: auto-detect from filename)")
	exportCmd.Flags().StringVarP(&exportOutput, "output", "o", "", "output file path (required)")
	exportCmd.Flags().StringVarP(&exportDelimiter, "delimiter", "d", ",", "CSV delimiter (default: comma)")
	exportCmd.Flags().BoolVar(&exportStream, "stream", false, "stream CSV exports incrementally to the output file")
	exportCmd.Flags().BoolVarP(&exportQuiet, "quiet", "q", false, "suppress informational messages")

	exportCmd.RegisterFlagCompletionFunc("connection", completeConnectionNames)
	exportCmd.RegisterFlagCompletionFunc("format", completeExportFormats)
}

type atomicCSVFile struct {
	file      *os.File
	writer    *csv.Writer
	tmpPath   string
	finalPath string
	finalized bool
}

func newAtomicCSVFile(filename, delimiter string) (*atomicCSVFile, error) {
	dir := filepath.Dir(filename)
	file, err := os.CreateTemp(dir, ".whodb-export-*.csv")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}

	if delimiter == "" {
		delimiter = ","
	}
	csvWriter := csv.NewWriter(file)
	csvWriter.Comma = rune(delimiter[0])

	return &atomicCSVFile{
		file:      file,
		writer:    csvWriter,
		tmpPath:   file.Name(),
		finalPath: filename,
	}, nil
}

func (f *atomicCSVFile) Write(record []string) error {
	return f.writer.Write(record)
}

func (f *atomicCSVFile) Close() error {
	if f.finalized {
		return nil
	}
	f.finalized = true

	f.writer.Flush()
	if err := f.writer.Error(); err != nil {
		_ = f.file.Close()
		_ = os.Remove(f.tmpPath)
		return fmt.Errorf("failed to flush CSV writer: %w", err)
	}
	if err := f.file.Sync(); err != nil {
		_ = f.file.Close()
		_ = os.Remove(f.tmpPath)
		return fmt.Errorf("failed to sync temp file: %w", err)
	}
	if err := f.file.Close(); err != nil {
		_ = os.Remove(f.tmpPath)
		return fmt.Errorf("failed to close temp file: %w", err)
	}
	if err := os.Rename(f.tmpPath, f.finalPath); err != nil {
		_ = os.Remove(f.finalPath)
		if err2 := os.Rename(f.tmpPath, f.finalPath); err2 != nil {
			_ = os.Remove(f.tmpPath)
			return fmt.Errorf("failed to save file: %w", err2)
		}
	}
	syncOutputDir(filepath.Dir(f.finalPath))
	_ = os.Chmod(f.finalPath, 0600)
	return nil
}

func (f *atomicCSVFile) Abort() {
	if f.finalized {
		return
	}
	f.finalized = true
	_ = f.file.Close()
	_ = os.Remove(f.tmpPath)
}

type csvQueryStreamWriter struct {
	file *atomicCSVFile
}

func (w *csvQueryStreamWriter) WriteColumns(columns []engine.Column) error {
	headers := make([]string, len(columns))
	for i, col := range columns {
		headers[i] = col.Name
	}
	return w.file.Write(headers)
}

func (w *csvQueryStreamWriter) WriteRow(row []string) error {
	return w.file.Write(row)
}

func exportTableToCSVStream(mgr *dbmgr.Manager, schema, table, filename, delimiter string) error {
	file, err := newAtomicCSVFile(filename, delimiter)
	if err != nil {
		return err
	}
	defer file.Abort()

	if _, err := mgr.ExportDataStream(schema, table, func(record []string, kinds []engine.CellKind) error {
		return file.Write(common.EscapeFormulaRow(record, kinds))
	}); err != nil {
		return err
	}
	return file.Close()
}

func exportQueryToCSVStream(ctx context.Context, mgr *dbmgr.Manager, query, filename, delimiter string) error {
	file, err := newAtomicCSVFile(filename, delimiter)
	if err != nil {
		return err
	}
	defer file.Abort()

	streamWriter := &csvQueryStreamWriter{file: file}
	if _, err := mgr.ExecuteQueryStream(ctx, query, streamWriter); err != nil {
		return err
	}
	return file.Close()
}

func syncOutputDir(dir string) {
	if dir == "" || dir == "." {
		return
	}
	if file, err := os.Open(dir); err == nil {
		_ = file.Sync()
		_ = file.Close()
	}
}
