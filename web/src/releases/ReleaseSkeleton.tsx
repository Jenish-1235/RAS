import { Card } from "../ui/Card";
import { Page } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import layout from "./ReleaseScreen.module.css";
import styles from "./ReleaseSkeleton.module.css";

const waves = [1, 2, 3];
const events = [1, 2, 3, 4];

/** The release page while it loads, shaped like the page: header, rail, wave cards and the aside. */
export function ReleaseSkeleton({ releaseId }: { releaseId: string }) {
  return (
    <Page>
      <div aria-busy="true" aria-label={`Loading release ${releaseId}`}>
        <div className={styles.header}>
          <Skeleton width="112px" height="28px" radius="md" />
          <div className={styles.headerRow}>
            <div className={styles.heading}>
              <Skeleton width="160px" height="12px" />
              <Skeleton width="260px" height="30px" />
              <Skeleton width="min(420px, 100%)" height="14px" />
            </div>
            <div className={styles.actions}>
              <Skeleton width="104px" height="32px" radius="md" />
              <Skeleton width="132px" height="32px" radius="md" />
            </div>
          </div>
        </div>

        <div className={layout.stack}>
          <Card padding="lg" className={layout.rail}>
            <Skeleton width="220px" height="14px" />
            <div className={styles.rail}>
              {waves.map((wave) => (
                <div key={wave} className={styles.railWave}>
                  <Skeleton width="12px" height="12px" radius="full" />
                  <Skeleton width="64px" height="12px" />
                  <Skeleton width="88px" height="10px" />
                </div>
              ))}
            </div>
          </Card>

          <div className={layout.layout}>
            <div className={layout.columns}>
              <div className={layout.main}>
                {waves.map((wave) => (
                  <Card key={wave} padding="none">
                    <div className={styles.waveHead}>
                      <Skeleton width="80px" height="16px" />
                      <Skeleton width="140px" height="14px" />
                    </div>
                    {wave === 2 && (
                      <div className={styles.waveBody}>
                        <Skeleton width="120px" height="12px" />
                        <Skeleton height="6px" radius="full" />
                        <Skeleton height="72px" radius="md" />
                      </div>
                    )}
                  </Card>
                ))}
              </div>
              <div className={layout.aside}>
                <Card padding="none">
                  <div className={styles.waveHead}>
                    <Skeleton width="56px" height="10px" />
                  </div>
                  {events.map((event) => (
                    <div key={event} className={styles.event}>
                      <Skeleton width="48px" height="12px" />
                      <div className={styles.lines}>
                        <Skeleton width="110px" height="12px" />
                        <Skeleton width="90%" height="12px" />
                      </div>
                    </div>
                  ))}
                </Card>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Page>
  );
}
