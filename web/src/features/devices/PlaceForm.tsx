import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, ApiError, unwrap } from "../../lib/api";

/** Gives a code to a computer. When the code is taken, offers to replace the
 * former computer, which happens after each reinstallation. */
export function PlaceForm({
  id,
  shortCode,
  code = "",
  onDone,
}: {
  id: string;
  shortCode: string;
  code?: string;
  onDone?: () => void;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const [value, setValue] = useState(code);
  const place = useMutation({
    mutationFn: (replace: boolean) =>
      unwrap(
        api.PUT("/devices/{id}/place", {
          params: { path: { id } },
          body: { code: value, replace },
        }),
      ),
    onSuccess: async () => {
      await Promise.all(
        ["unplaced", "rooms", "device"].map((key) => client.invalidateQueries({ queryKey: [key] })),
      );
      onDone?.();
    },
  });
  const taken = place.error instanceof ApiError && place.error.code === "code_taken";
  return (
    <form
      className="space-y-3"
      onSubmit={(event) => {
        event.preventDefault();
        place.mutate(false);
      }}
    >
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-56">
          <Field label={t("unplaced.code", { short: shortCode })}>
            {(ids) => (
              <input
                {...ids}
                value={value}
                dir="ltr"
                required
                placeholder="S1-PC07"
                maxLength={21}
                autoComplete="off"
                onChange={(event) => {
                  setValue(event.target.value);
                  place.reset();
                }}
                className={inputClass}
              />
            )}
          </Field>
        </div>
        <Button type="submit" disabled={place.isPending}>
          {t("unplaced.place")}
        </Button>
      </div>
      {taken ? (
        <div role="alert" className="space-y-3 rounded-md border border-line p-3">
          <p>{t("unplaced.replaceText", { code: value.toUpperCase() })}</p>
          <Button variant="secondary" onClick={() => place.mutate(true)}>
            {t("unplaced.replace")}
          </Button>
        </div>
      ) : (
        place.isError && <ErrorMessage error={place.error} />
      )}
    </form>
  );
}
