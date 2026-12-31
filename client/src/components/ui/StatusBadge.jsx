import React from "react";
import PropTypes from "prop-types";
import styles from "./StatusBadge.module.css";

/** A one or two word state: neutral, good or bad. */
export default function StatusBadge({ tone = "neutral", children }) {
  return <span className={`${styles.badge} ${styles[tone]}`}>{children}</span>;
}

StatusBadge.propTypes = {
  tone: PropTypes.oneOf(["neutral", "good", "bad"]),
  children: PropTypes.node.isRequired,
};
