# Report the median

Add the median to `Summary` and to its one-line form, after the mean:

    count=3 min=1 max=3 mean=2 median=2

For an even number of values the median is the mean of the two middle
values. `Summarize` must not change the order of the caller's slice. An empty
list still prints `count=0`.

The example in README.md must stay accurate: update it so that the output it
shows is exactly what the code prints.
