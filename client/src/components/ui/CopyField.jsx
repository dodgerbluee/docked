import React, { useState } from "react";
import PropTypes from "prop-types";
import { Check, Copy } from "lucide-react";
import Button from "./Button";
import styles from "./CopyField.module.css";

/** Text to paste elsewhere, with a button that copies it. */
export default function CopyField({ value, label }) {
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);

  const copy = async () => {
    try {
      // Browsers only offer the clipboard on https and localhost.
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setFailed(true);
    }
  };

  return (
    <div>
      <div className={styles.field}>
        <code className={styles.value} aria-label={label}>
          {value}
        </code>
        <Button variant="outline" size="sm" icon={copied ? Check : Copy} onClick={copy}>
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      {failed && (
        <p className={styles.note} role="alert">
          This browser does not allow copying here. Select the text and copy it yourself.
        </p>
      )}
    </div>
  );
}

CopyField.propTypes = {
  value: PropTypes.string.isRequired,
  label: PropTypes.string.isRequired,
};
