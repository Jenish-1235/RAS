import { useQueryClient } from "@tanstack/react-query";
import { Pause, RotateCcw, ShieldCheck } from "lucide-react";
import { approveRelease, pauseRelease, rollBackRelease } from "../api/client";
import type { Release, Target, Wave } from "../api/contract";
import { queryKeys } from "../api/queries";
import { formatDuration } from "../lib/format";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { waitingApproval } from "./release";

/** "us-east-1 switches to 2.3.0 with blue-green after a 10 min preview. asia-south1 starts a canary at 10%." */
function whatStarts(wave: Wave, tag: string, targets: Map<string, Target>): string {
  return wave.rollouts
    .map((rollout) => {
      const name = targets.get(rollout.targetId)?.name ?? rollout.targetId;
      const first = rollout.steps[0];
      if (rollout.strategy === "blue-green") {
        const preview = first && first.holdSeconds > 0 ? ` after a ${formatDuration(first.holdSeconds)} preview` : "";
        return `${name} switches to ${tag} with blue-green${preview}.`;
      }
      return first ? `${name} starts a canary at ${first.weight}%.` : `${name} starts a canary.`;
    })
    .join(" ");
}

type ReleaseActionsProps = {
  release: Release;
  targets: Map<string, Target>;
};

/** The header's actions: only the ones the API lists in availableActions, each behind a confirmation. */
export function ReleaseActions({ release, targets }: ReleaseActionsProps) {
  const queryClient = useQueryClient();
  const name = `${release.serviceId} ${release.version.tag}`;
  const can = (action: Release["availableActions"][number]) => release.availableActions.includes(action);
  const next = waitingApproval(release)?.wave ?? release.waves.find((w) => w.status === "pending");

  async function run(action: (releaseId: string) => Promise<Release>) {
    const updated = await action(release.id);
    queryClient.setQueryData(queryKeys.release(release.id), updated);
    // The action wrote a ledger entry and changed the list row; both are stale now.
    void queryClient.invalidateQueries({ queryKey: queryKeys.releaseEvents(release.id) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.releases, exact: true });
  }

  return (
    <>
      {can("rollback") && (
        <ConfirmDialog
          tone="danger"
          title={`Roll back ${name}?`}
          description={`Traffic on every wave running ${release.version.tag} returns to ${release.replaces.tag} within seconds. Waves that haven't started won't start.`}
          confirmLabel="Roll back"
          onConfirm={() => run(rollBackRelease)}
          trigger={
            <Button variant="danger">
              <RotateCcw aria-hidden="true" /> Roll back
            </Button>
          }
        />
      )}
      {can("pause") && (
        <ConfirmDialog
          tone="neutral"
          title={`Pause ${name}?`}
          description="Every target keeps its current traffic weight. No step, gate or wave moves forward until the release is resumed."
          confirmLabel="Pause release"
          onConfirm={() => run(pauseRelease)}
          trigger={
            <Button variant="secondary">
              <Pause aria-hidden="true" /> Pause
            </Button>
          }
        />
      )}
      {can("approve") && (
        <ConfirmDialog
          tone="neutral"
          title={next ? `Approve ${next.name} for ${name}?` : `Approve ${name}?`}
          description={next ? whatStarts(next, release.version.tag, targets) : "The release moves on to its next wave."}
          confirmLabel={next ? `Approve ${next.name}` : "Approve"}
          onConfirm={() => run(approveRelease)}
          trigger={
            <Button variant="primary">
              <ShieldCheck aria-hidden="true" /> {next ? `Approve ${next.name}` : "Approve"}
            </Button>
          }
        />
      )}
    </>
  );
}
