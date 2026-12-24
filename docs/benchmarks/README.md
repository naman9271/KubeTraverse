# Benchmarks

Measured on 2026-12-24 with `make bench`. The raw output is in [`results.json`](results.json) and [`memory.txt`](memory.txt).

| | |
|---|---|
| CPU | Intel Core i5-12450HX, 12 threads, a laptop that was in normal use |
| System | Ubuntu 24.04.5, kernel 7.0.0-44, about 11 GB of memory |
| Go | 1.27.5, `CGO_ENABLED=0` for the memory test |
| Code | 0.1.0-dev, before the first tagged commit |

## Offline assessment

Each bundle is generated. It repeats a Deployment, Service, ConfigMap, PersistentVolumeClaim and Ingress, so the number of references for each object is constant. There were seven runs of each size. Times are the median with the range in brackets.

| Objects | Findings | Parse | Assess | JSON | Total |
|---:|---:|---:|---:|---:|---:|
| 100 | 448 | 6 ms (5–8) | 27 ms (23–47) | 6 ms (5–11) | 38 ms (33–66) |
| 1,000 | 4,390 | 57 ms (42–65) | 162 ms (114–178) | 60 ms (49–96) | 281 ms (211–321) |
| 10,000 | 43,810 | 444 ms (403–543) | 1.13 s (1.08–1.22) | 526 ms (466–539) | 2.08 s (1.98–2.28) |

`Assess` includes everything between parsing and output, such as the graph, the rules and digests. Measured alone, the graph took 94 ms and the rules 192 ms for 10,000 objects. SARIF took 83 ms.

The next table is for the whole command, including start-up, the schema check of the JSON report and writing it. Memory is the highest resident set size.

| Objects | Memory | Wall time |
|---:|---:|---:|
| 100 | 41 MiB (41–42) | 0.14 s |
| 1,000 | 90 MiB (87–92) | 0.45 s |
| 10,000 | 288 MiB (258–295) | 2.59 s |

The goal was 1,000 objects in less than 5 seconds and 256 MiB, and this machine meets it. 10,000 objects need more than 256 MiB, mostly for the 47 MB report.

These times cannot be compared with earlier versions of this page, because the laptop ran slower on the day. Run side by side, commit `e13a5d5` and this version both took about 0.5 s for 1,000 objects. The older one used 63 MiB and made fewer checks.

The most expensive input we know is a bundle in which every Pod fails several checks. For 10,000 such Pods, single runs gave:

| Output | Memory | Wall time |
|---|---:|---:|
| JSON, 111 MB | 434–461 MiB | 4.7–4.9 s |
| HTML | 823 MiB | 11.5 s |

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
