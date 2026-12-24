# Benchmarks

Measured on 2026-12-24 with `make bench`. The raw output is in [`results.json`](results.json) and [`memory.txt`](memory.txt).

| | |
|---|---|
| CPU | Intel Core i5-12450HX, 12 threads, a laptop that was in normal use |
| System | Ubuntu 24.04.5, kernel 7.0.0-44, about 11 GB of memory |
| Go | 1.27.5, `CGO_ENABLED=0` for the memory test |
| Code | 0.1.0-dev, before the first tagged commit |

## Offline assessment

Each bundle is generated. It repeats a Deployment, Service, ConfigMap, PersistentVolumeClaim and Ingress, so the number of references for each object is constant. There were nine runs of each size. Times are the median with the range in brackets.

| Objects | Findings | Parse | Assess | JSON | Total |
|---:|---:|---:|---:|---:|---:|
| 100 | 267 | 3 ms (2–4) | 9 ms (9–12) | 2 ms (2–2) | 15 ms (13–16) |
| 1,000 | 2,607 | 27 ms (24–32) | 81 ms (78–84) | 13 ms (13–14) | 122 ms (118–126) |
| 10,000 | 26,007 | 232 ms (229–242) | 782 ms (772–796) | 136 ms (121–142) | 1.15 s (1.14–1.17) |

`Assess` includes everything between parsing and output, such as the graph, the rules and digests. Measured alone, the graph took 53 ms and the rules 68 ms for 10,000 objects. SARIF took 28 ms.

The next table is for the whole command, including start-up, the schema check of the JSON report and writing it. Memory is the highest resident set size.

| Objects | Memory | Wall time |
|---:|---:|---:|
| 100 | 33 MiB (33–34) | 0.08 s |
| 1,000 | 62 MiB (59–64) | 0.23 s |
| 10,000 | 313 MiB (293–334) | 1.92 s |

The goal was 1,000 objects in less than 5 seconds and 256 MiB, and this machine meets it. 10,000 objects need more than 256 MiB, mostly for the 27 MB report.

## Snapshot

Taken seven times from each local cluster, with nodes and quotas included:

| Cluster | Requests | Retries | Time |
|---|---:|---:|---:|
| kind, Kubernetes v1.37.0 | 10 | 0 | 13–24 ms |
| K3s v1.37.4+k3s1 | 11 | 0 | 19–31 ms |

A local cluster has almost no network delay, so expect longer times elsewhere. A test with a simulated API server fixes the number of requests under failures:

| Situation | Requests | Retries |
|---|---:|---:|
| Everything works | 12 | 0 |
| Storage is forbidden | 12 | 0 |
| One kind returns 503 | 14 | 2 |
| One API group returns 503 | 12 | 2 |

## Repeat it

```bash
make bench
```

`RUNS=15 make bench` changes the number of runs. The script needs GNU `time` as `/usr/bin/time`.
