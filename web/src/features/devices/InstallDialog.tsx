import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";

function Command({ label, text }: { label: string; text: string }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  return (
    <div className="space-y-2">
      <p className="font-medium">{label}</p>
      <code
        dir="ltr"
        className="block max-h-32 overflow-y-auto rounded-md border border-line bg-paper p-3 text-sm break-all select-all"
      >
        {text}
      </code>
      <Button
        variant="secondary"
        onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
      >
        {t(copied ? "install.copied" : "install.copy")}
      </Button>
    </div>
  );
}

export function InstallDialog({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const create = useMutation({
    mutationFn: (uses: number) => unwrap(api.POST("/enrollment-keys", { body: { uses } })),
  });
  if (create.data) {
    const options = `install -server ${create.data.server} -key ${create.data.key}`;
    return (
      <Modal title={t("install.title")} onClose={onClose}>
        <div className="space-y-5">
          <Command label={t("install.windows")} text={`.\\labpulse-agent.exe ${options}`} />
          <Command label={t("install.linux")} text={`sudo ./labpulse-agent ${options}`} />
          <p>{t("install.codeHint")}</p>
          <p className="text-muted">{t("install.once")}</p>
          <Button onClick={onClose}>{t("app.close")}</Button>
        </div>
      </Modal>
    );
  }
  return (
    <Modal title={t("install.title")} onClose={onClose}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          create.mutate(Number(new FormData(event.currentTarget).get("uses")));
        }}
      >
        <Field label={t("install.uses")} hint={t("install.usesHint")}>
          {(ids) => (
            <input
              {...ids}
              name="uses"
              type="number"
              min={1}
              max={10000}
              defaultValue={1}
              required
              className={inputClass}
            />
          )}
        </Field>
        {create.isError && <ErrorMessage error={create.error} />}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" onClick={onClose}>
            {t("app.cancel")}
          </Button>
          <Button type="submit" disabled={create.isPending}>
            {t("install.create")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
