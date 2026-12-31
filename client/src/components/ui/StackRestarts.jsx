import React from "react";
import PropTypes from "prop-types";
import { alsoRestarted } from "../../utils/stackRestarts";

/** Says which containers an upgrade restarts besides the ones it is for. */
export default function StackRestarts({ upgraded, containers, className }) {
  const names = alsoRestarted(upgraded, containers);
  if (names.length === 0) return null;
  return (
    <p className={className}>
      {names.length === 1
        ? "This container is in the same stack and restarts too: "
        : `These ${names.length} containers are in the same stack and restart too: `}
      <strong>{names.join(", ")}</strong>.
    </p>
  );
}

StackRestarts.propTypes = {
  upgraded: PropTypes.arrayOf(PropTypes.object).isRequired,
  containers: PropTypes.arrayOf(PropTypes.object).isRequired,
  className: PropTypes.string,
};
