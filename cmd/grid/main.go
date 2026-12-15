// Command grid submits immutable dataset partitions and inspects progress.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	role := "cli"
	switch {
	case len(args) == 1 && args[0] == "demo":
		role = "demo"
	case len(args) == 2 && args[0] == "inspect":
	case len(args) >= 2 && args[0] == "submit":
	default:
		return errors.New("usage: grid demo | submit datasets/key ... | inspect JOB_ID")
	}
	c, err := config.Load(role)
	if err != nil {
		return err
	}
	conn, err := transport.Dial(c)
	if err != nil {
		return err
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var id string
	if args[0] == "inspect" {
		id = args[1]
	} else {
		keys := args[1:]
		if role == "demo" {
			obj, err := storage.Connect(c.Objects)
			if err != nil {
				return err
			}
			if err = obj.Prepare(ctx); err != nil {
				return fmt.Errorf("prepare bucket: %w", err)
			}
			for _, body := range []string{"one\ntwo\n", "three\nfour\nfive"} {
				key := "datasets/" + uuid.NewString()
				if err = obj.Put(ctx, key, strings.NewReader(body), int64(len(body))); err != nil {
					return err
				}
				keys = append(keys, key)
			}
		}
		job, err := client.Submit(ctx, &pb.SubmitRequest{InputKeys: keys})
		if err != nil {
			return err
		}
		id = job.JobId
		fmt.Println(id)
		if role != "demo" {
			return nil
		}
	}
	for {
		j, err := client.Inspect(ctx, &pb.InspectRequest{JobId: id})
		if err != nil {
			return err
		}
		if role != "demo" || j.State == "succeeded" || j.State == "failed" || j.State == "cancelled" {
			fmt.Printf("%s %d/%d partitions, %d lines\n", j.State, j.Completed, j.Partitions, j.Lines)
			if role == "demo" && (j.State != "succeeded" || j.Lines != 5 || j.Completed != 2) {
				return errors.New("demo failed")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
