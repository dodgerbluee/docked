import React, { useMemo, useState } from "react";
import PropTypes from "prop-types";
import { containersByName } from "../../../hooks/useBlocklist";
import Button from "../../ui/Button";
import Checkbox from "../../ui/Checkbox";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import styles from "./BlocklistModal.module.css";

const key = (name) => name.toLowerCase();

/** One tick per container name. Names with no container right now stay listed. */
export default function BlocklistModal({ containers, blocked, onSave, onClose }) {
  const [chosen, setChosen] = useState(() => new Map(blocked.map((name) => [key(name), name])));
  const [added, setAdded] = useState([]);
  const [search, setSearch] = useState("");
  const [newName, setNewName] = useState("");

  const entries = useMemo(() => {
    const known = containersByName(containers);
    const names = new Set(known.map((entry) => key(entry.name)));
    const missing = [...blocked, ...added]
      .filter((name) => !names.has(key(name)))
      .map((name) => ({ name, image: "", sources: new Set() }));
    return [...known, ...missing];
  }, [containers, blocked, added]);

  const query = key(search.trim());
  const shown = entries.filter(({ name, image, sources }) =>
    [name, image, ...sources].some((text) => key(text).includes(query))
  );
  const isDirty =
    chosen.size !== new Set(blocked.map(key)).size ||
    blocked.some((name) => !chosen.has(key(name)));

  const toggle = (name, block) =>
    setChosen((current) => {
      const next = new Map(current);
      if (block) next.set(key(name), name);
      else next.delete(key(name));
      return next;
    });

  const add = () => {
    const name = newName.trim().replace(/^\//, "");
    if (!name) return;
    setAdded((current) => [...current, name]);
    toggle(name, true);
    setNewName("");
  };

  return (
    <FormModal
      title="Edit the upgrade blocklist"
      description="Docked still shows ticked containers, but cannot upgrade them. A name counts for every source."
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={() => onSave([...chosen.values()])}
      submitLabel={`Save (${chosen.size})`}
    >
      <Input
        label="Search"
        type="search"
        value={search}
        onChange={(event) => setSearch(event.target.value)}
      />
      <div className={styles.list}>
        {shown.map(({ name, image, sources }) => (
          <Checkbox
            key={key(name)}
            label={name}
            helperText={[image, ...sources].filter(Boolean).join(" · ") || "Not running right now"}
            checked={chosen.has(key(name))}
            onChange={(block) => toggle(name, block)}
          />
        ))}
        {shown.length === 0 && <p className={styles.empty}>No container has that name.</p>}
      </div>
      <div className={styles.add}>
        <Input
          label="Block another name"
          value={newName}
          onChange={(event) => setNewName(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== "Enter") return;
            event.preventDefault();
            add();
          }}
        />
        <Button variant="outline" onClick={add} disabled={!newName.trim()}>
          Add name
        </Button>
      </div>
    </FormModal>
  );
}

BlocklistModal.propTypes = {
  containers: PropTypes.array.isRequired,
  blocked: PropTypes.arrayOf(PropTypes.string).isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
