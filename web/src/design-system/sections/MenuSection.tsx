import { ChevronDown, Copy, FileText, ListFilter, Pause, Play, RotateCcw, Settings } from "lucide-react";
import { useState } from "react";
import { Button } from "../../ui/Button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../../ui/DropdownMenu";
import { Tooltip, type TooltipSide } from "../../ui/Tooltip";
import { Section, Specimen } from "../Section";

const rings: { side: TooltipSide; ring: string; traffic: string }[] = [
  { side: "top", ring: "ring-1", traffic: "5%" },
  { side: "right", ring: "ring-2", traffic: "25%" },
  { side: "bottom", ring: "ring-3", traffic: "50%" },
  { side: "left", ring: "ring-4", traffic: "100%" },
];

export function MenuSection() {
  const [drivers, setDrivers] = useState({ push: true, gitops: false });
  const picked = [drivers.push && "Push", drivers.gitops && "GitOps"].filter(Boolean).join(", ");

  return (
    <Section
      id="menus"
      number={9}
      title="Tooltips and menus"
      rule="Menus and tooltips float on the highest surface. Destructive items say what they destroy."
    >
      <Specimen label="Action menu · danger last">
        <DropdownMenu>
          <DropdownMenuTrigger>
            <Button>
              Release actions <ChevronDown aria-hidden="true" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem icon={<FileText />}>View evidence</DropdownMenuItem>
            <DropdownMenuItem icon={<Copy />} shortcut="⌘C">
              Copy digest
            </DropdownMenuItem>
            <DropdownMenuItem icon={<Pause />}>Pause release</DropdownMenuItem>
            <DropdownMenuItem icon={<Play />} disabled>
              Resume release
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem icon={<RotateCcw />} tone="danger">
              Roll back eu-west-1
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button disabled>
          Release actions <ChevronDown aria-hidden="true" />
        </Button>
      </Specimen>

      <Specimen label="Checkbox menu · stays open">
        <DropdownMenu>
          <DropdownMenuTrigger>
            <Button variant="ghost">
              <ListFilter aria-hidden="true" /> Driver: {picked || "any"}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuLabel>Driver</DropdownMenuLabel>
            <DropdownMenuCheckboxItem
              checked={drivers.push}
              onCheckedChange={(push) => setDrivers((d) => ({ ...d, push }))}
            >
              Push
            </DropdownMenuCheckboxItem>
            <DropdownMenuCheckboxItem
              checked={drivers.gitops}
              onCheckedChange={(gitops) => setDrivers((d) => ({ ...d, gitops }))}
            >
              GitOps
            </DropdownMenuCheckboxItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </Specimen>

      <Specimen label="Tooltip · icon buttons">
        <Tooltip content="Copy digest" shortcut={["⌘", "C"]}>
          <Button variant="ghost" iconOnly aria-label="Copy digest">
            <Copy aria-hidden="true" />
          </Button>
        </Tooltip>
        <Tooltip content="View evidence">
          <Button variant="ghost" iconOnly aria-label="View evidence">
            <FileText aria-hidden="true" />
          </Button>
        </Tooltip>
        <Tooltip content="Pause release">
          <Button variant="ghost" iconOnly aria-label="Pause release">
            <Pause aria-hidden="true" />
          </Button>
        </Tooltip>
        <Tooltip content="Release settings">
          <Button variant="ghost" iconOnly aria-label="Release settings">
            <Settings aria-hidden="true" />
          </Button>
        </Tooltip>
      </Specimen>

      <Specimen label="Tooltip · sides">
        {rings.map((r) => (
          <Tooltip key={r.side} side={r.side} content={`Open ${r.ring}`}>
            <Button size="sm">
              {r.ring} · {r.traffic}
            </Button>
          </Tooltip>
        ))}
      </Specimen>
    </Section>
  );
}
