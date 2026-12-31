import "@fontsource/ibm-plex-sans-arabic/400.css";
import "@fontsource/ibm-plex-sans-arabic/500.css";
import "@fontsource/ibm-plex-sans-arabic/600.css";
import { QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { sessionQuery } from "./features/auth/session";
import { I18nProvider } from "./i18n";
import { ApiError } from "./lib/api";
import { applyTheme, initialTheme } from "./lib/preferences";
import { router } from "./routes/router";
import "./styles.css";

applyTheme(initialTheme());

const client = new QueryClient({
  queryCache: new QueryCache({
    // A session that ended on the server sends the person to the sign-in page.
    onError: (error) => {
      if (error instanceof ApiError && error.code === "no_session")
        client.setQueryData(sessionQuery.queryKey, null);
    },
  }),
  defaultOptions: {
    queries: { retry: (count, error) => count < 2 && (error as ApiError).code === "network" },
  },
});

const root = document.getElementById("root");
if (!root) throw new Error("#root is missing");
createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={client}>
      <I18nProvider>
        <RouterProvider router={router} />
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
);
