// This file keeps the benchmark tasks out of the NonnoFactory module: each
// task repository under tasks/*/repo is its own module, and the hidden tests
// and reference solutions under tasks/*/hidden and tasks/*/solution are not
// meant to compile on their own.
module nonnobench.invalid/tasks

go 1.22
