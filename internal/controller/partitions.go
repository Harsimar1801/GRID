package controller

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
)

func (s *Server) partitions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, "GET")
		return
	}
	id := r.PathValue("id")
	if !datasetID(w, id) {
		return
	}
	d, err := s.Datasets.Catalog.Get(r.Context(), id)
	if err != nil {
		datasetError(w, err)
		return
	}
	opts, err := partitionOptions(r.URL.RawQuery, d.Format)
	if err != nil {
		problem(w, 400, "InvalidArgument", "invalid partition options")
		return
	}
	setDatasetDeadlines(w, false)
	manifest, err := (partition.Engine{}).Plan(r.Context(), s.Datasets.Objects, d, opts)
	if errors.Is(err, partition.ErrTooMany) {
		problem(w, 413, "ResourceExhausted", "too many partitions, increase partition size")
		return
	}
	if err != nil {
		datasetError(w, err)
		return
	}
	send(w, 200, manifest)
}

func partitionOptions(query, format string) (partition.Options, error) {
	opts := partition.Options{TargetBytes: 8 << 20, Header: format == "csv"}
	params, err := url.ParseQuery(query)
	if err != nil {
		return opts, err
	}
	for key, values := range params {
		if len(values) != 1 {
			return opts, ingest.ErrInvalid
		}
		switch key {
		case "target_bytes":
			opts.TargetBytes, err = strconv.ParseInt(values[0], 10, 64)
		case "max_records":
			opts.MaxRecords, err = strconv.ParseInt(values[0], 10, 64)
		case "header":
			if format != "csv" || values[0] != "true" && values[0] != "false" {
				return opts, ingest.ErrInvalid
			}
			opts.Header = values[0] == "true"
		default:
			return opts, ingest.ErrInvalid
		}
		if err != nil || opts.TargetBytes < 1 || opts.MaxRecords < 0 {
			return opts, ingest.ErrInvalid
		}
	}
	return opts, nil
}
