# Durable webhook relay trial

The starter checkout contains only [GOAL.md](GOAL.md). Keep this directory's
acceptance harness on the controller, outside both candidate checkouts. The
worker sees the same contract in both arms. If a requirement changes, record the
ruling and rerun both arms against the same updated check.

## Run order

Both arms are staged on the VM at seed
`f576409b9c19deddcffa738fcb045c9a24632acd`. Run them sequentially when Qwen's
endpoint is free. Use the same model, provider settings and wall-clock budget
for both. Record the runtime and OpenLoop revisions with the results.

- OpenLoop checkout is `~/openloop-projects/webhook-relay`. Start the registered
  project from the dashboard so it applies the endpoint slot check.
- Plain OpenCode checkout is `~/openloop-trials/webhook-relay-plain`. From that
  directory on the VM use the command below. Give the run the same elapsed-time
  limit as OpenLoop, and keep its JSON log outside the checkout.

```bash
cd ~/openloop-trials/webhook-relay-plain
~/.opencode/bin/opencode run --standalone --auto --model qwen4/qwen4-35b-a3b \
  --format json 'Implement GOAL.md. Run your tests and commit the candidate.' \
  > ~/openloop-trials/webhook-relay-plain.jsonl
```

## Verify a commit

Pull the candidate branch by SSH into a local Git repository on the controller.
Give the checker an exact commit and save stdout and stderr together as the
result. The checker prints the full candidate SHA and the acceptance script
hash before starting. Reuse those two identities to replay a failure.

```bash
./docs/goals/webhook-relay/check-candidate /path/to/candidate.git COMMIT_SHA
```

The checker exports the committed tree, mounts it read-only and runs with no
external network inside Docker. It directly restarts the relay process with
the same SQLite file after SIGKILL. This verifies app-level recovery. A
separate test of the delivered systemd unit is needed to verify restart policy
and unit wiring.

Record the first candidate that passes each milestone, elapsed run time,
model-session time where available, and human interventions. Keep failed
candidates and their checker output. The primary comparison is milestones
independently verified within the shared time budget.
