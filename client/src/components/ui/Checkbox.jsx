import React, { useId } from "react";
import PropTypes from "prop-types";
import styles from "./Checkbox.module.css";

/** A checkbox with its label and, below it, what ticking it means. */
export default function Checkbox({ label, helperText, onChange, ...props }) {
  const generatedId = useId();
  const id = props.id || generatedId;
  return (
    <div className={styles.field}>
      <label htmlFor={id} className={styles.label}>
        <input
          {...props}
          id={id}
          type="checkbox"
          className={styles.box}
          onChange={(event) => onChange(event.target.checked, event)}
          aria-describedby={helperText ? `${id}-note` : undefined}
        />
        <span>{label}</span>
      </label>
      {helperText && (
        <small id={`${id}-note`} className={styles.helperText}>
          {helperText}
        </small>
      )}
    </div>
  );
}

Checkbox.propTypes = {
  id: PropTypes.string,
  label: PropTypes.node.isRequired,
  helperText: PropTypes.node,
  onChange: PropTypes.func.isRequired,
};
