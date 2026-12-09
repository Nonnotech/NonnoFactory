# stats

Summarizes a list of measurements.

```go
fmt.Println(stats.Summarize([]float64{4, 1, 3, 10}))
// count=4 min=1 max=10 mean=4.5 median=3.5
```

An empty list prints `count=0`.

Numbers are printed in the shortest form that reads back to the same value.
