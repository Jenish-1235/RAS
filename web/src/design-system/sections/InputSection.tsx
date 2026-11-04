import { useEffect, useRef, useState } from "react";
import { Checkbox } from "../../ui/Checkbox";
import { Field } from "../../ui/Field";
import { Input } from "../../ui/Input";
import { SearchInput } from "../../ui/SearchInput";
import { Section, Specimen } from "../Section";
import styles from "./InputSection.module.css";

const imageReference = "registry.gitlab.com/acme/checkout-api:2.3.0";
const digest = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08";
const digestLength = digest.length;

export function InputSection() {
  const [digestValue, setDigestValue] = useState(digest);
  const [search, setSearch] = useState("");
  const [filledSearch, setFilledSearch] = useState("checkout-api");
  const [largeSearch, setLargeSearch] = useState("");
  const [picked, setPicked] = useState({ fra: true, ams: false });
  const searchRef = useRef<HTMLInputElement>(null);

  // The caller binds the shortcut: "/" focuses the first search box, unless someone is typing.
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key !== "/" || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
      const target = e.target as HTMLElement;
      if (target.isContentEditable || target.closest("input, textarea, select")) return;
      e.preventDefault();
      searchRef.current?.focus();
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  return (
    <Section
      id="inputs"
      number={7}
      title="Inputs"
      rule="Labels stay visible in every state. An error says how to recover, and replaces the hint until the value is valid."
    >
      <Specimen label="States">
        <div className={styles.grid}>
          <Field label="Image reference" hint="The image release-agent rolls out, with its tag or digest.">
            <Input placeholder={imageReference} />
          </Field>
          <Field label="Image reference" hint="The image release-agent rolls out, with its tag or digest.">
            <Input defaultValue={imageReference} />
          </Field>
          <Field
            label="Image reference"
            hint="The image release-agent rolls out, with its tag or digest."
            error={`Enter a full image reference, for example ${imageReference}`}
          >
            <Input defaultValue="checkout-api" />
          </Field>
          <Field label="Image reference" hint="Locked while ring-2 is rolling out.">
            <Input defaultValue="registry.gitlab.com/acme/checkout-api:2.2.4" disabled />
          </Field>
        </div>
      </Specimen>
      <Specimen label="Sizes · 32 / 40">
        <div className={styles.grid}>
          <Field label="Target">
            <Input defaultValue="eu-west-1" />
          </Field>
          <Field label="Target">
            <Input size="lg" defaultValue="eu-west-1" />
          </Field>
        </div>
      </Specimen>
      <Specimen label="Mono · technical values">
        <div className={styles.wide}>
          <Field
            label="Image digest"
            hint="The digest @release-managers approved for checkout-api 2.3.0."
            aside={`${digestValue.length} / ${digestLength}`}
          >
            <Input mono value={digestValue} onChange={(e) => setDigestValue(e.target.value)} spellCheck={false} />
          </Field>
        </div>
      </Specimen>
      <Specimen label="Search">
        <div className={styles.grid}>
          <SearchInput
            ref={searchRef}
            aria-label="Find a service, release or target"
            placeholder="Find a service, release or target"
            shortcut="/"
            value={search}
            onValueChange={setSearch}
          />
          <SearchInput
            aria-label="Find a service, release or target"
            placeholder="Find a service, release or target"
            shortcut="/"
            value={filledSearch}
            onValueChange={setFilledSearch}
          />
          <SearchInput
            aria-label="Find a service, release or target"
            placeholder="Find a service, release or target"
            shortcut="/"
            value=""
            onValueChange={() => {}}
            disabled
          />
        </div>
      </Specimen>
      <Specimen label="Checkbox · unchecked, checked, disabled">
        <div className={styles.checks}>
          <Checkbox label="ams-dc1" checked={picked.ams} onCheckedChange={(ams) => setPicked({ ...picked, ams })} />
          <Checkbox label="fra-dc1" checked={picked.fra} onCheckedChange={(fra) => setPicked({ ...picked, fra })} />
          <Checkbox label="iad-dc1" note="In production" checked={false} onCheckedChange={() => {}} disabled />
          <Checkbox label="lab" note="In staging" checked onCheckedChange={() => {}} disabled />
        </div>
      </Specimen>
      <Specimen label="Search · lg · 40">
        <div className={styles.grid}>
          <SearchInput
            aria-label="Find a service, release or target"
            placeholder="Find a service, release or target"
            size="lg"
            value={largeSearch}
            onValueChange={setLargeSearch}
          />
        </div>
      </Specimen>
    </Section>
  );
}
