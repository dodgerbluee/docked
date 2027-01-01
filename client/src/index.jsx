import React from "react";
import ReactDOM from "react-dom/client";
import { createBrowserRouter, RouterProvider } from "react-router-dom";
import { Provider as UrqlProvider } from "urql";
import { graphqlClient } from "./graphql/client";
import "./tokens.css";
import "./index.css";
import App from "./App";
import ErrorBoundary from "./components/ErrorBoundary";

// Install the global axios interceptor that tracks backend reachability.
// Must be imported before any component renders so the interceptor is in
// place before the first API request fires.
import "./utils/backendStatus";

// Add scrollbar visibility on scroll
let scrollTimeout;
const handleScroll = () => {
  document.documentElement.classList.add("scrolling");
  clearTimeout(scrollTimeout);
  scrollTimeout = setTimeout(() => {
    document.documentElement.classList.remove("scrolling");
  }, 1000); // Keep visible for 1 second after scrolling stops
};

// Add scroll listener to show scrollbar when scrolling
if (typeof window !== "undefined") {
  window.addEventListener("scroll", handleScroll, { passive: true });
  // Also handle scroll on body/elements that might scroll
  window.addEventListener("wheel", handleScroll, { passive: true });
}

const router = createBrowserRouter([{ path: "*", element: <App /> }]);

const root = ReactDOM.createRoot(document.getElementById("root"));
root.render(
  <React.StrictMode>
    <ErrorBoundary>
      <UrqlProvider value={graphqlClient}>
        <RouterProvider router={router} />
      </UrqlProvider>
    </ErrorBoundary>
  </React.StrictMode>
);
