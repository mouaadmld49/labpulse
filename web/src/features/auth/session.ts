import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { createContext, use } from "react";
import { api, ApiError, unwrap, type Session, type User } from "../../lib/api";

/** Current session, or null when nobody is signed in. */
export const sessionQuery = queryOptions({
  queryKey: ["session"],
  queryFn: async (): Promise<Session | null> => {
    try {
      return await unwrap(api.GET("/auth/session"));
    } catch (error) {
      if (error instanceof ApiError && error.code === "no_session") return null;
      throw error;
    }
  },
});

/** The person signed in. Only for pages shown inside the shell. */
export function useUser(): User {
  const user = use(UserContext);
  if (!user) throw new Error("no user");
  return user;
}

export const UserContext = createContext<User | null>(null);

export function useLogout() {
  const client = useQueryClient();
  const navigate = useNavigate();
  return useMutation({
    mutationFn: () => unwrap(api.POST("/auth/logout")),
    onSuccess: async () => {
      // The next person may not have the right to see this page.
      await navigate({ to: "/" });
      client.setQueryData(sessionQuery.queryKey, null);
      // Nothing seen by this person must remain for the next one. The session
      // itself stays in the cache: the page displayed depends on it.
      client.removeQueries({ predicate: (query) => query.queryKey[0] !== "session" });
    },
  });
}
