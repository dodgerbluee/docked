import React, { useEffect, useState } from "react";
import PropTypes from "prop-types";
import styles from "./UserAvatar.module.css";

/** An account's picture, or its initial when there is none. */
export default function UserAvatar({ src, name, size = 40 }) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [src]);

  const style = { width: size, height: size, fontSize: Math.max(13, size * 0.42) };
  if (src && !failed) {
    return (
      <img
        className={styles.avatar}
        style={style}
        src={src}
        alt=""
        onError={() => setFailed(true)}
      />
    );
  }
  return (
    <span className={styles.avatar} style={style} aria-hidden="true">
      {(name || "?").trim().charAt(0).toUpperCase()}
    </span>
  );
}

UserAvatar.propTypes = {
  src: PropTypes.string,
  name: PropTypes.string,
  size: PropTypes.number,
};
