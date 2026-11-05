import type { Environment, Service, Target } from "../api/contract";
import { Checkbox } from "../ui/Checkbox";
import { workloadLabel } from "./service";
import styles from "./PlacementPicker.module.css";

type PlacementPickerProps = {
  service: Service;
  environments: Environment[];
  targets: Target[];
  value: Service["placement"];
  onChange: (next: Service["placement"]) => void;
};

/**
 * The targets a service runs on, per environment and ring. Only targets that
 * can run the service's workload type are offered; the rest are counted.
 */
export function PlacementPicker({ service, environments, targets, value, onChange }: PlacementPickerProps) {
  const byId = new Map(targets.map((t) => [t.id, t]));
  const placedIn = (env: string) => new Set(value.find((p) => p.environment === env)?.targetIds);

  function toggle(env: string, targetId: string, on: boolean) {
    onChange(
      service.path.map(({ environment: e }) => {
        const ids = placedIn(e);
        if (e === env) {
          if (on) ids.add(targetId);
          else ids.delete(targetId);
        }
        return { environment: e, targetIds: [...ids] };
      }),
    );
  }

  return (
    <div className={styles.picker}>
      {service.path.map(({ environment: name }) => {
        const environment = environments.find((e) => e.name === name);
        if (!environment) return null;
        const placed = placedIn(name);
        const members = environment.groups.flatMap((g) => g.targetIds).map((id) => byId.get(id)).filter((t): t is Target => t !== undefined);
        const cannot = members.filter((t) => !t.runs.includes(service.runs)).length;
        return (
          <fieldset key={name} className={styles.environment}>
            <legend className={styles.name}>{name}</legend>
            {environment.groups.map((group) => {
              const compatible = group.targetIds.map((id) => byId.get(id)).filter((t): t is Target => t !== undefined && t.runs.includes(service.runs));
              if (compatible.length === 0) return null;
              return (
                <div key={group.name} className={styles.group}>
                  {environment.groups.length > 1 && <p className={styles.ring}>{group.name}</p>}
                  {compatible.map((t) => (
                    <Checkbox
                      key={t.id}
                      label={t.name}
                      note={t.status === "ready" ? t.location : `${t.location} · ${t.status.replace("-", " ")}`}
                      checked={placed.has(t.id)}
                      onCheckedChange={(on) => toggle(name, t.id, on)}
                    />
                  ))}
                </div>
              );
            })}
            {members.length === cannot && <p className={styles.note}>No target in {name} can run a {workloadLabel[service.runs]}.</p>}
            {cannot > 0 && members.length > cannot && (
              <p className={styles.note}>
                {cannot} other target{cannot === 1 ? "" : "s"} in {name} can't run a {workloadLabel[service.runs]}.
              </p>
            )}
          </fieldset>
        );
      })}
    </div>
  );
}
