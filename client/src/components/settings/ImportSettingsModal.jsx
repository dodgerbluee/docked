import React, { useState } from "react";
import PropTypes from "prop-types";
import axios from "axios";
import FormModal from "../ui/FormModal";
import Input from "../ui/Input";
import { API_BASE_URL } from "../../utils/api";
import { toast } from "../../utils/toast";

const count = (n, one) => `${n} ${one}${n === 1 ? "" : "s"}`;

/** What happened, with what the file cannot bring along. */
function summary({ appsAdded, appsKnown, sourcesLeftOut, webhooksLeftOut }) {
  const parts = [`Settings imported. ${count(appsAdded, "repo")} added`];
  if (appsKnown) parts.push(`, ${appsKnown} already there`);
  parts.push(".");
  const missing = [];
  if (sourcesLeftOut) missing.push(count(sourcesLeftOut, "source"));
  if (webhooksLeftOut) missing.push(count(webhooksLeftOut, "webhook"));
  if (missing.length) parts.push(` Add ${missing.join(" and ")} again yourself.`);
  return parts.join("");
}

export default function ImportSettingsModal({ onClose }) {
  const [file, setFile] = useState(null);

  const submit = async () => {
    let content;
    try {
      content = JSON.parse(await file.text());
    } catch {
      throw new Error("This file could not be read. Choose the JSON file from Export settings.");
    }
    try {
      const { data } = await axios.post(`${API_BASE_URL}/api/user/import-config`, content);
      toast.success(summary(data));
    } catch (err) {
      throw new Error(err.response?.data?.error || "The server could not be reached. Try again.", {
        cause: err,
      });
    }
  };

  return (
    <FormModal
      title="Import settings"
      description="Adds the repos from the file and takes over its batch schedule and preferences. Nothing is removed. Sources and webhooks are not in the file with their keys, so add those again yourself."
      size="sm"
      isDirty={Boolean(file)}
      onClose={onClose}
      onSubmit={submit}
      submitLabel="Import"
      busyLabel="Importing…"
      submitDisabled={!file}
    >
      <Input
        label="Settings file"
        type="file"
        accept="application/json,.json"
        onChange={(event) => setFile(event.target.files[0] || null)}
      />
    </FormModal>
  );
}

ImportSettingsModal.propTypes = { onClose: PropTypes.func.isRequired };
