package workload

// Independent operations publish one final result per partition. Global
// operations require a reducer over exactly one result per planned ID.
type Aggregation string

const (
	Independent Aggregation = "independent"
	Global      Aggregation = "global"
)

type Operation interface {
	Aggregation() Aggregation
}

type Reducer interface {
	Operation
	Reduce(orderedIDs []string, committed map[string]Result) (Result, error)
}
