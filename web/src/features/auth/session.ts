import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, unwrap, type Session } from "../../lib/api";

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

export function useLogout() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => unwrap(api.POST("/auth/logout")),
    onSuccess: () => {
      client.setQueryData(sessionQuery.queryKey, null);
      // Nothing seen by this person must remain for the next one. The session
      // itself stays in the cache: the page displayed depends on it.
      client.removeQueries({ predicate: (query) => query.queryKey[0] !== "session" });
    },
  });
}
