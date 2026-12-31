import React, { useId } from "react";
import PropTypes from "prop-types";
import styles from "./Input.module.css";

/** A labelled native select, matching Input. */
export default function Select({ label, options, helperText, className = "", ...props }) {
  const generatedId = useId();
  const id = props.id || generatedId;
  return (
    <div className={`${styles.formGroup} ${className}`}>
      <label htmlFor={id} className={styles.label}>
        {label}
      </label>
      <select
        {...props}
        id={id}
        className={styles.input}
        aria-describedby={helperText ? `${id}-note` : undefined}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
      {helperText && (
        <small id={`${id}-note`} className={styles.helperText}>
          {helperText}
        </small>
      )}
    </div>
  );
}

Select.propTypes = {
  id: PropTypes.string,
  label: PropTypes.string.isRequired,
  options: PropTypes.arrayOf(
    PropTypes.shape({ value: PropTypes.string.isRequired, label: PropTypes.string.isRequired })
  ).isRequired,
  helperText: PropTypes.node,
  className: PropTypes.string,
};
