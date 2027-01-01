import React, { useEffect, useRef, useState } from "react";
import PropTypes from "prop-types";
import { Check, Copy } from "lucide-react";
import Button from "../ui/Button";
import styles from "./SSOProviderModal.module.css";

/** Where the provider sends people back to, with a button to copy it. */
export default function CallbackAddress({ address }) {
  const [result, setResult] = useState(null); // "copied" | "failed"
  const timer = useRef(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const copy = async () => {
    clearTimeout(timer.current);
    try {
      // Browsers only offer the clipboard on https and localhost.
      await navigator.clipboard.writeText(address);
      setResult("copied");
      timer.current = setTimeout(() => setResult(null), 2000);
    } catch {
      setResult("failed");
    }
  };

  return (
    <div className={styles.callback}>
      <span className={styles.label}>Callback address</span>
      <code className={styles.address}>{address}</code>
      <Button
        fullWidth
        icon={result === "copied" ? Check : Copy}
        onClick={copy}
        aria-label="Copy callback address"
      >
        {result === "copied" ? "Copied" : "Copy"}
      </Button>
      <span role="status" className={result === "failed" ? styles.bad : "sr-only"}>
        {result === "copied" && "Callback address copied"}
        {result === "failed" && "Could not copy. Select the address and copy it yourself."}
      </span>
    </div>
  );
}

CallbackAddress.propTypes = { address: PropTypes.string.isRequired };
