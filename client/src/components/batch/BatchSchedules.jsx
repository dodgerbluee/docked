import React, { useState } from "react";
import PropTypes from "prop-types";
import { BATCH_JOB_TYPES, BATCH_JOB_TYPE_LABELS } from "../../constants/batch";
import { useBatchSchedules } from "../../hooks/useBatchSchedules";
import { useFormValues } from "../../hooks/useFormValues";
import { formatInterval } from "../../utils/batchFormatters";
import { toast } from "../../utils/toast";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Button from "../ui/Button";
import Checkbox from "../ui/Checkbox";
import FormModal from "../ui/FormModal";
import Input from "../ui/Input";
import LoadError from "../ui/LoadError";
import Select from "../ui/Select";

const JOBS = [
  {
    type: BATCH_JOB_TYPES.DOCKER_HUB_PULL,
    detail: "Looks for new versions of your containers' images.",
  },
  {
    type: BATCH_JOB_TYPES.TRACKED_APPS_CHECK,
    detail: "Looks for new releases of the repos you follow.",
  },
  {
    type: BATCH_JOB_TYPES.APP_VERSION_SCAN,
    detail: "Looks for new versions of the apps your runners report.",
  },
];
const UNITS = [
  { value: "minutes", label: "Minutes" },
  { value: "hours", label: "Hours" },
];
const NOT_SET = { enabled: false, intervalMinutes: 60 };

function ScheduleModal({ type, schedule, onSave, onClose }) {
  const wholeHours = schedule.intervalMinutes % 60 === 0;
  const { values, setValue, bind, isDirty } = useFormValues({
    enabled: schedule.enabled,
    every: String(wholeHours ? schedule.intervalMinutes / 60 : schedule.intervalMinutes),
    unit: wholeHours ? "hours" : "minutes",
  });

  const save = async () => {
    const every = Number(values.every);
    if (!Number.isInteger(every) || every < 1) throw new Error("Enter a whole number, 1 or more.");
    await onSave(type, {
      enabled: values.enabled,
      intervalMinutes: values.unit === "hours" ? every * 60 : every,
    });
  };

  return (
    <FormModal
      title={`Edit ${BATCH_JOB_TYPE_LABELS[type]}`}
      size="sm"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={save}
    >
      <Checkbox
        label="Run on a schedule"
        checked={values.enabled}
        onChange={(checked) => setValue("enabled", checked)}
      />
      <Input label="Run every" type="number" min="1" step="1" required {...bind("every")} />
      <Select label="Unit" options={UNITS} {...bind("unit")} />
    </FormModal>
  );
}

ScheduleModal.propTypes = {
  type: PropTypes.string.isRequired,
  schedule: PropTypes.object.isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};

/** When each scan runs by itself. */
export default function BatchSchedules({ onSaved }) {
  const { schedules, error, load, save } = useBatchSchedules(onSaved);
  const [editing, setEditing] = useState(null);

  return (
    <SettingSection title="Schedules" description="Scans that run by themselves.">
      {error && <LoadError onRetry={load}>The schedules could not be loaded: {error}</LoadError>}
      {schedules && !error && (
        <SettingRows>
          {JOBS.map(({ type, detail }) => {
            const { enabled, intervalMinutes } = schedules[type] || NOT_SET;
            return (
              <SettingRow
                key={type}
                title={BATCH_JOB_TYPE_LABELS[type]}
                badge={enabled ? `Every ${formatInterval(intervalMinutes)}` : "Off"}
                badgeTone={enabled ? "good" : "neutral"}
                detail={detail}
              >
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={`Edit ${BATCH_JOB_TYPE_LABELS[type]}`}
                  onClick={() => setEditing(type)}
                >
                  Edit
                </Button>
              </SettingRow>
            );
          })}
        </SettingRows>
      )}
      {editing && (
        <ScheduleModal
          type={editing}
          schedule={schedules[editing] || NOT_SET}
          onClose={() => setEditing(null)}
          onSave={async (type, schedule) => {
            await save(type, schedule);
            toast.success("Schedule saved.");
          }}
        />
      )}
    </SettingSection>
  );
}

BatchSchedules.propTypes = { onSaved: PropTypes.func };
