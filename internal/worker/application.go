package worker

import (
	"bytes"
	"context"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/sandbox"
)

func (a *Agent) graphReader(client pb.GridServiceClient, task *pb.Assignment) sandbox.DependencyReader {
	return func(ctx context.Context, index int) ([]byte, error) {
		ordinal := uint32(index)
		var data bytes.Buffer
		err := a.fetchPart(ctx, client, task, &data, nil, &ordinal)
		if err != nil {
			return nil, err
		}
		return data.Bytes(), nil
	}
}
