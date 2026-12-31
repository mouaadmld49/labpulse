import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type User } from "../../lib/api";
import { sessionQuery } from "../auth/session";
import { UserDialog } from "./UserDialog";

export function UsersPage() {
  const { t } = useI18n();
  const { data: session } = useQuery(sessionQuery);
  const [dialog, setDialog] = useState<"new" | User | null>(null);
  const users = useInfiniteQuery({
    queryKey: ["users"],
    initialPageParam: "",
    queryFn: ({ pageParam }) =>
      unwrap(api.GET("/users", { params: { query: pageParam ? { cursor: pageParam } : {} } })),
    getNextPageParam: (page) => page.nextCursor,
  });

  let content;
  if (users.isPending) content = <Loading />;
  else if (users.isError)
    content = <LoadError error={users.error} retry={() => void users.refetch()} />;
  else {
    const list = users.data.pages.flatMap((page) => page.items);
    content =
      list.length === 0 ? (
        <p className="py-16 text-center text-muted">{t("users.empty")}</p>
      ) : (
        <div className="mt-6 overflow-x-auto rounded-lg border border-line bg-surface">
          <table className="w-full text-start">
            <thead className="border-b border-line text-sm text-muted">
              <tr>
                {(
                  [
                    "users.name",
                    "users.role",
                    "users.totp",
                    "users.status",
                    "users.actions",
                  ] as const
                ).map((key) => (
                  <th key={key} scope="col" className="px-4 py-3 text-start font-medium">
                    {t(key)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {list.map((user) => (
                <tr key={user.id} className={user.disabled ? "text-muted" : ""}>
                  <th scope="row" className="px-4 py-3 text-start font-medium">
                    <span className="block">
                      <bdi>{user.displayName}</bdi>
                    </span>
                    <bdi className="text-sm font-normal text-muted">{user.email}</bdi>
                  </th>
                  <td className="px-4 py-3">{t(`role.${user.role}`)}</td>
                  <td className="px-4 py-3">
                    {t(user.totpEnabled ? "users.totp.on" : "users.totp.off")}
                  </td>
                  <td className="px-4 py-3">
                    {t(user.disabled ? "users.disabled" : "users.active")}
                  </td>
                  <td className="px-4 py-2">
                    <Button
                      variant="secondary"
                      aria-label={t("users.editNamed", { name: user.displayName })}
                      onClick={() => setDialog(user)}
                    >
                      {t("users.edit")}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
  }
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("users.title")}</h1>
        <Button onClick={() => setDialog("new")}>{t("users.add")}</Button>
      </div>
      {content}
      {users.hasNextPage && (
        <Button
          variant="secondary"
          className="mt-4"
          disabled={users.isFetchingNextPage}
          onClick={() => void users.fetchNextPage()}
        >
          {t("app.more")}
        </Button>
      )}
      {dialog && (
        <UserDialog
          {...(dialog === "new" ? {} : { user: dialog })}
          isSelf={dialog !== "new" && dialog.id === session?.user.id}
          onClose={() => setDialog(null)}
        />
      )}
    </>
  );
}
