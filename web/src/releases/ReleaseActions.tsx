import { useQueryClient } from "@tanstack/react-query";
import { Pause, Play, RotateCcw, ShieldCheck } from "lucide-react";
import { approveRelease, pauseRelease, resumeRelease, rollBackRelease, skipReleaseWait } from "../api/client";
import type { Release, Target } from "../api/contract";
import { queryKeys } from "../api/queries";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { toast } from "../ui/Toast";
import { waitingApproval, whatStarts } from "./release";
import { SkipWaitDialog } from "./SkipWaitDialog";

type ReleaseActionsProps = {
  release: Release;
  targets: Map<string, Target>;
};

/** The header's actions: only the ones the API lists in availableActions, each behind a confirmation. */
export function ReleaseActions({ release, targets }: ReleaseActionsProps) {
  const queryClient = useQueryClient();
  const name = `${release.serviceId} ${release.version.tag}`;
  const can = (action: Release["availableActions"][number]) => release.availableActions.includes(action);
  const next = waitingApproval(release)?.stage ?? release.stages.find((w) => w.status === "pending");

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
          description={`Traffic on every stage running ${release.version.tag} returns to ${release.replaces.tag} within seconds. Stages that haven't started won't start.`}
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
          description="Every target keeps its current traffic. No step, gate or stage moves forward until someone resumes it. Rolling back still works while it's paused."
          confirmLabel="Pause release"
          onConfirm={() => run(pauseRelease)}
          trigger={
            <Button variant="secondary">
              <Pause aria-hidden="true" /> Pause
            </Button>
          }
        />
      )}
      {can("resume") && (
        <Button
          variant="secondary"
          onClick={() =>
            run(resumeRelease).catch((error: unknown) =>
              toast({ title: "Couldn't resume", description: error instanceof Error ? error.message : String(error), tone: "danger" }),
            )
          }
        >
          <Play aria-hidden="true" /> Resume
        </Button>
      )}
      {can("skip-wait") && <SkipWaitDialog release={release} onSkip={(reason) => run((id) => skipReleaseWait(id, { reason }))} />}
      {can("approve") && (
        <ConfirmDialog
          tone="neutral"
          title={next ? `Approve ${next.name} for ${name}?` : `Approve ${name}?`}
          description={next ? whatStarts(next, release.version.tag, targets) : "The release moves on to its next stage."}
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
