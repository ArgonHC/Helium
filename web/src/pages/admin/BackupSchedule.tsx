// Scheduled backups: interval, retention and an optional off-site copy to
// S3-compatible storage or WebDAV. Secrets are write-only: an empty field
// keeps the stored value.

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  getBackupSchedule,
  runBackupSchedule,
  saveBackupSchedule,
  testBackupSchedule,
  type BackupSchedule,
  type BackupScheduleInput,
  type BackupScheduleView,
  type BackupTarget,
} from "../../api/admin";
import { isApiError } from "../../api/errors";
import { Checkbox, Section, SelectField, Switch } from "../../components/form";
import { Alert, Button, Spinner, TextField } from "../../components/ui";
import { apiErrorText } from "../../i18n";
import { formatDateTime } from "../../lib/format";
import { toast } from "../../stores/toasts";

const SCHEDULE_KEY = ["admin", "backup-schedule"] as const;
const INTERVALS = [1, 2, 3, 4, 6, 8, 12, 24, 48, 72, 168];

interface Draft {
  schedule: BackupSchedule;
  s3Secret: string;
  webdavPassword: string;
}

function draftOf(view: BackupScheduleView): Draft {
  return { schedule: view.schedule, s3Secret: "", webdavPassword: "" };
}

function inputOf(d: Draft): BackupScheduleInput {
  return {
    ...d.schedule,
    s3_secret_key: d.s3Secret || null,
    webdav_password: d.webdavPassword || null,
  };
}

export function BackupScheduleSection({ onRun }: { onRun: () => void }) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: SCHEDULE_KEY,
    queryFn: getBackupSchedule,
    refetchInterval: (q) => (q.state.data?.running ? 3000 : false),
  });
  if (query.isError) return <Alert>{apiErrorText(query.error)}</Alert>;
  if (!query.data) {
    return (
      <div className="flex justify-center py-4">
        <Spinner label={t("app.loading")} />
      </div>
    );
  }
  return (
    <ScheduleForm
      key={query.data.schedule.updated_at ?? "new"}
      view={query.data}
      onRun={onRun}
    />
  );
}

function ScheduleForm({
  view,
  onRun,
}: {
  view: BackupScheduleView;
  onRun: () => void;
}) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const [draft, setDraft] = useState<Draft>(() => draftOf(view));
  const [busy, setBusy] = useState<"save" | "test" | "run" | null>(null);
  const [fieldError, setFieldError] = useState<{
    field: string;
    message: string;
  } | null>(null);
  const sc = draft.schedule;
  const set = (patch: Partial<BackupSchedule>) =>
    setDraft((d) => ({ ...d, schedule: { ...d.schedule, ...patch } }));
  const setS3 = (patch: Partial<BackupSchedule["s3"]>) =>
    set({ s3: { ...sc.s3, ...patch } });
  const setDav = (patch: Partial<BackupSchedule["webdav"]>) =>
    set({ webdav: { ...sc.webdav, ...patch } });
  const errorFor = (field: string) =>
    fieldError?.field === field ? fieldError.message : null;
  const dirty =
    JSON.stringify(inputOf(draft)) !== JSON.stringify(inputOf(draftOf(view)));

  const handle = async (kind: "save" | "test" | "run") => {
    if (busy) return;
    setBusy(kind);
    setFieldError(null);
    try {
      if (kind === "save") {
        const saved = await saveBackupSchedule(inputOf(draft));
        qc.setQueryData(SCHEDULE_KEY, saved);
        toast("admin.backups.schedule.saved", "success");
      } else if (kind === "test") {
        await testBackupSchedule(inputOf(draft));
        toast("admin.backups.schedule.testOk", "success");
      } else {
        await runBackupSchedule();
        toast("admin.backups.schedule.runStarted", "info");
        await qc.invalidateQueries({ queryKey: SCHEDULE_KEY });
        onRun();
      }
    } catch (err) {
      if (isApiError(err) && err.field)
        setFieldError({ field: err.field, message: apiErrorText(err) });
      else toast("ui.errorWithReason", "error", { reason: apiErrorText(err) });
    } finally {
      setBusy(null);
    }
  };

  const hours = Array.from({ length: 24 }, (_, h) => ({
    value: String(h),
    label: `${String(h).padStart(2, "0")}:00`,
  }));
  const st = view.state;
  return (
    <Section
      title={t("admin.backups.schedule.title")}
      description={t("admin.backups.schedule.description")}
    >
      <Switch
        label={t("admin.backups.schedule.enabled")}
        checked={sc.enabled}
        onChange={(v) => set({ enabled: v })}
      />
      <div className="grid gap-4 sm:grid-cols-3">
        <SelectField
          label={t("admin.backups.schedule.interval")}
          value={String(sc.interval_hours)}
          onChange={(e) => set({ interval_hours: Number(e.target.value) })}
          options={INTERVALS.map((h) => ({
            value: String(h),
            label: t("admin.backups.schedule.every", { count: h }),
          }))}
        />
        <SelectField
          label={t("admin.backups.schedule.hour")}
          hint={t("admin.backups.schedule.timeZone", { zone: view.time_zone })}
          value={String(sc.hour)}
          onChange={(e) => set({ hour: Number(e.target.value) })}
          options={hours}
        />
        <TextField
          label={t("admin.backups.schedule.keep")}
          type="number"
          min={1}
          max={100}
          value={sc.keep}
          error={errorFor("keep")}
          onChange={(e) => set({ keep: Number(e.target.value) })}
        />
      </div>

      <SelectField
        label={t("admin.backups.schedule.target")}
        value={sc.target}
        onChange={(e) => set({ target: e.target.value as BackupTarget })}
        options={(["none", "s3", "webdav"] as const).map((v) => ({
          value: v,
          label: t(`admin.backups.schedule.targets.${v}`),
        }))}
        hint={
          sc.target === "none"
            ? t("admin.backups.schedule.noneHint")
            : t("admin.backups.schedule.remoteHint")
        }
      />
      {sc.target === "s3" && (
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t("admin.backups.schedule.s3Endpoint")}
            placeholder="https://s3.eu-central-1.amazonaws.com"
            value={sc.s3.endpoint}
            error={errorFor("s3.endpoint")}
            onChange={(e) => setS3({ endpoint: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.s3Region")}
            placeholder="us-east-1"
            value={sc.s3.region}
            onChange={(e) => setS3({ region: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.s3Bucket")}
            value={sc.s3.bucket}
            error={errorFor("s3.bucket")}
            onChange={(e) => setS3({ bucket: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.s3Prefix")}
            placeholder="helium/"
            value={sc.s3.prefix}
            onChange={(e) => setS3({ prefix: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.s3AccessKey")}
            autoComplete="off"
            value={sc.s3.access_key}
            error={errorFor("s3.access_key")}
            onChange={(e) => setS3({ access_key: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.s3SecretKey")}
            type="password"
            autoComplete="new-password"
            placeholder={
              view.has_s3_secret_key
                ? t("admin.backups.schedule.secretStored")
                : ""
            }
            value={draft.s3Secret}
            error={errorFor("s3.secret_key")}
            onChange={(e) =>
              setDraft((d) => ({ ...d, s3Secret: e.target.value }))
            }
          />
          <Checkbox
            className="sm:col-span-2"
            label={t("admin.backups.schedule.s3PathStyle")}
            description={t("admin.backups.schedule.s3PathStyleHint")}
            checked={sc.s3.path_style}
            onChange={(v) => setS3({ path_style: v })}
          />
        </div>
      )}
      {sc.target === "webdav" && (
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            className="sm:col-span-2"
            label={t("admin.backups.schedule.webdavUrl")}
            placeholder="https://cloud.example.com/remote.php/dav/files/admin/helium/"
            value={sc.webdav.url}
            error={errorFor("webdav.url")}
            onChange={(e) => setDav({ url: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.webdavUser")}
            autoComplete="off"
            value={sc.webdav.username}
            onChange={(e) => setDav({ username: e.target.value })}
          />
          <TextField
            label={t("admin.backups.schedule.webdavPassword")}
            type="password"
            autoComplete="new-password"
            placeholder={
              view.has_webdav_password
                ? t("admin.backups.schedule.secretStored")
                : ""
            }
            value={draft.webdavPassword}
            onChange={(e) =>
              setDraft((d) => ({ ...d, webdavPassword: e.target.value }))
            }
          />
        </div>
      )}
      {sc.target !== "none" && (
        <TextField
          className="sm:max-w-xs"
          label={t("admin.backups.schedule.remoteKeep")}
          hint={t("admin.backups.schedule.remoteKeepHint")}
          type="number"
          min={0}
          max={1000}
          value={sc.remote_keep}
          error={errorFor("remote_keep")}
          onChange={(e) => set({ remote_keep: Number(e.target.value) })}
        />
      )}

      <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
        <dt className="text-muted">{t("admin.backups.schedule.nextRun")}</dt>
        <dd>
          {view.next_run_at
            ? formatDateTime(view.next_run_at, i18n.language)
            : t("admin.backups.schedule.off")}
        </dd>
        <dt className="text-muted">{t("admin.backups.schedule.lastRun")}</dt>
        <dd>
          {view.running ? (
            <span className="inline-flex items-center gap-2">
              <Spinner small />
              {t("admin.backups.schedule.runningNow")}
            </span>
          ) : st.last_run_at ? (
            `${formatDateTime(st.last_run_at, i18n.language)}${st.last_backup ? ` · ${st.last_backup}` : ""}`
          ) : (
            "–"
          )}
        </dd>
        {sc.target !== "none" && (
          <>
            <dt className="text-muted">
              {t("admin.backups.schedule.lastUpload")}
            </dt>
            <dd>
              {st.last_upload_at
                ? formatDateTime(st.last_upload_at, i18n.language)
                : "–"}
            </dd>
          </>
        )}
      </dl>
      {!view.running && st.last_error && (
        <Alert>
          {t("admin.backups.schedule.lastError", { error: st.last_error })}
        </Alert>
      )}
      {!view.running && st.last_upload_error && (
        <Alert tone="warning">
          {t("admin.backups.schedule.lastUploadError", {
            error: st.last_upload_error,
          })}
        </Alert>
      )}

      <div className="flex flex-wrap justify-end gap-2">
        {sc.target !== "none" && (
          <Button
            variant="secondary"
            aria-busy={busy === "test" || undefined}
            onClick={() => void handle("test")}
          >
            {busy === "test" && <Spinner small />}
            {t("admin.backups.schedule.test")}
          </Button>
        )}
        <Button
          variant="secondary"
          disabled={dirty || view.running || !view.available}
          onClick={() => void handle("run")}
        >
          {t("admin.backups.schedule.runNow")}
        </Button>
        <Button
          disabled={!dirty}
          aria-busy={busy === "save" || undefined}
          onClick={() => void handle("save")}
        >
          {busy === "save" && <Spinner small />}
          {t("ui.save")}
        </Button>
      </div>
    </Section>
  );
}
