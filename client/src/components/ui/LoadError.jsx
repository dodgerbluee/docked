import React from "react";
import PropTypes from "prop-types";
import Alert from "./Alert";
import Button from "./Button";
import styles from "./LoadError.module.css";

/** A read that failed, said plainly, with the way to try it again. */
export default function LoadError({ children, onRetry }) {
  return (
    <Alert variant="error" role="alert">
      <div className={styles.content}>
        <span>{children}</span>
        <Button variant="outline" size="sm" onClick={() => onRetry()}>
          Retry
        </Button>
      </div>
    </Alert>
  );
}

LoadError.propTypes = {
  children: PropTypes.node.isRequired,
  onRetry: PropTypes.func.isRequired,
};
