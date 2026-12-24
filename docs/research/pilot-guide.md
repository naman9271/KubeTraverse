# Interviews and pilots

Status on 2026-12-24: **no interviews and no pilots have taken place.** This page is the plan for them. Results belong in the table at the end, including the negative ones.

## Interviews

Goal: five people who have moved workloads between clusters or maintain charts for several distributions. Continue only if at least three of them describe a recurring problem that this could help with.

Ask before you take notes or record. Do not show the tool before the first five questions.

1. When did a workload last fail after a move to another cluster? What broke?
2. How did you find out, and how long did it take to fix?
3. Which tools did you use, and what was left to do by hand?
4. Which read permissions would you give such a tool? Which data must not leave your environment?
5. Would you check this all the time in CI, or only during a migration? What would make it too noisy?
6. Would a recorded profile of the target change a decision? Why, or why not?
7. Would you try a short demo? What would make you keep using it?

## Pilot

Goal: three people who are not the author complete these steps with the documentation alone. Allow 45 minutes, and do not help. Every point where they get stuck becomes an issue.

1. Install the command and run `examples/demo/run.sh`.
2. Create the read-only role on a test cluster and take a snapshot.
3. Read the profile and decide whether they would share it.
4. Assess one of their own rendered charts.
5. Explain in their own words what one `fail` and one `unknown` result mean.
6. Fix or declare one of them, and compare the two reports.

Then ask: Was a result wrong? Was one missing? Would you use it again?

## Record

Write down only what the person agreed to. Leave out names unless they want to be named.

| Date | Kind | Role | Consent | Completed | Problems and decision |
|---|---|---|---|---|---|
| | | | | | |
