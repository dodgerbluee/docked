import React from "react";
import PropTypes from "prop-types";
import { Navigate, useLocation } from "react-router-dom";
import ErrorBoundary from "../components/ErrorBoundary";
import SectionTabs from "../components/ui/SectionTabs";
import styles from "./SectionPage.module.css";

/** A page of tabs, one address each. An unknown tab goes to the first one. */
export default function SectionPage({ title, tabs, children }) {
  const { pathname } = useLocation();
  const requested = pathname.split("/")[2];
  const active = tabs.find((tab) => tab.id === requested);
  if (!active) return <Navigate to={tabs[0].path} replace />;

  return (
    <div>
      <h2 className={styles.title}>{title}</h2>
      <SectionTabs label={title} tabs={tabs} active={active.id} />
      <ErrorBoundary key={active.id}>{children(active.id)}</ErrorBoundary>
    </div>
  );
}

SectionPage.propTypes = {
  title: PropTypes.string.isRequired,
  tabs: PropTypes.arrayOf(PropTypes.object).isRequired,
  children: PropTypes.func.isRequired,
};
