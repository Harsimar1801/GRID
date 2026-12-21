import { useState, useRef, FormEvent } from "react";
import {
  Database,
  FileUp,
  Play,
  SlidersHorizontal,
  Cpu,
  CheckCircle2,
} from "lucide-react";
import { Cluster, Dataset, bytes, message, request, useRead } from "./api";

export const operations: Record<string, string> = {
  "csv.filter": "Filter records",
  "csv.select": "Select columns",
  "csv.transform": "Transform columns",
  "csv.aggregate": "Numeric aggregation",
  "csv.group": "Grouped aggregation",
  "csv.sort": "Sort records",
  "jsonl.filter": "Filter objects",
  "jsonl.extract": "Extract fields",
  "jsonl.transform": "Transform fields",
  "jsonl.validate": "Validate fields",
  "text.words": "Word frequency",
  "text.lines": "Line count",
  "text.stats": "Text statistics",
  "image.resize": "Resize images",
  "image.compress": "Compress images",
  "image.convert": "Convert format",
  "image.grayscale": "Grayscale",
};
const types = {
  csv: ["CSV", ".csv"],
  jsonl: ["JSON Lines", ".jsonl"],
  text: ["Plain text", ".txt"],
  images: ["Image collection", ".png,.jpg,.jpeg"],
};
type Format = keyof typeof types;
function choices(format: Format) {
  return Object.keys(operations).filter((k) =>
    k.startsWith((format === "images" ? "image" : format) + "."),
  );
}

function configure(kind: string, data: FormData) {
  const val = (key: string) => String(data.get(key) ?? "");
  const list = (key: string) =>
    val(key)
      .split(",")
      .map((x) => x.trim());
  const [format, action] = kind.split(".");
  const column = val("column"),
    field = val("field");
  if (format === "image")
    return {
      kind,
      image: {
        format: val("output"),
        width: Number(val("width")),
        height: Number(val("height")),
        quality: Number(val("quality")),
      },
    };
  switch (action) {
    case "filter":
      return {
        kind,
        filter: { field, compare: val("compare"), value: val("value") },
      };
    case "select":
    case "extract":
      return { kind, fields: list("fields") };
    case "aggregate":
      return { kind, column };
    case "group":
      return { kind, column, group_by: list("group") };
    case "sort":
      return {
        kind,
        sort: {
          column,
          numeric: data.has("numeric"),
          descending: data.has("descending"),
        },
      };
    case "transform":
      if (format === "csv")
        return {
          kind,
          csv_edits: [
            { column, action: val("edit"), from: val("from"), to: val("to") },
          ],
        };
      return {
        kind,
        json_edits: [
          {
            field,
            action: val("edit"),
            value:
              val("edit") === "set" ? JSON.parse(val("literal")) : undefined,
          },
        ],
      };
    case "validate":
      return { kind, rules: [{ field, type: val("type") }] };
    default:
      return { kind };
  }
}

function Fields({ kind }: { kind: string }) {
  const [edit, set] = useState(kind === "csv.transform" ? "trim" : "set");
  const [output, change] = useState(kind === "image.compress" ? "jpeg" : "png");
  const column = (
    <label>
      Column
      <input name="column" required maxLength={128} />
    </label>
  );
  const field = (
    <label>
      Field
      <input name="field" required maxLength={128} />
    </label>
  );
  if (kind.startsWith("image"))
    return (
      <div className="fields">
        {kind.endsWith("resize") && (
          <>
            {["width", "height"].map((x) => (
              <label key={x}>
                {x === "width" ? "Width" : "Height"} (px)
                <input
                  name={x}
                  type="number"
                  defaultValue={512}
                  min={1}
                  max={2048}
                  required
                />
              </label>
            ))}
          </>
        )}
        <label>
          Output format
          <select
            name="output"
            value={output}
            onChange={(e) => change(e.target.value)}
          >
            {kind !== "image.compress" && <option value="png">PNG</option>}
            <option value="jpeg">JPEG</option>
          </select>
        </label>
        {output === "jpeg" && (
          <label>
            JPEG quality
            <input
              type="number"
              name="quality"
              min={1}
              max={100}
              defaultValue={85}
              required
            />
          </label>
        )}
      </div>
    );
  switch (kind) {
    case "csv.filter":
    case "jsonl.filter":
      return (
        <>
          {field}
          <div className="fields">
            <label>
              Comparison
              <select name="compare">
                {Object.entries({
                  eq: "Equals",
                  ne: "Does not equal",
                  contains: "Contains",
                  gt: "Greater than",
                  lt: "Less than",
                }).map(([v, l]) => (
                  <option value={v} key={v}>
                    {l}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Value
              <input name="value" maxLength={1024} />
            </label>
          </div>
        </>
      );
    case "csv.select":
    case "jsonl.extract":
      return (
        <label>
          Fields, separated by commas
          <input name="fields" required />
        </label>
      );
    case "csv.aggregate":
      return column;
    case "csv.group":
      return (
        <>
          {column}
          <label>
            Group by columns, separated by commas
            <input name="group" required />
          </label>
        </>
      );
    case "csv.sort":
      return (
        <>
          {column}
          <div className="tools">
            <label className="check">
              <input name="numeric" type="checkbox" />
              Numeric
            </label>
            <label className="check">
              <input name="descending" type="checkbox" />
              Descending
            </label>
          </div>
        </>
      );
    case "csv.transform":
      return (
        <>
          {column}
          <label>
            Transformation
            <select
              name="edit"
              value={edit}
              onChange={(e) => set(e.target.value)}
            >
              <option value="trim">Trim spaces</option>
              <option value="lower">Lowercase</option>
              <option value="upper">Uppercase</option>
              <option value="replace">Replace text</option>
            </select>
          </label>
          {edit === "replace" && (
            <div className="fields">
              <label>
                From
                <input name="from" required />
              </label>
              <label>
                To
                <input name="to" />
              </label>
            </div>
          )}
        </>
      );
    case "jsonl.transform":
      return (
        <>
          {field}
          <label>
            Action
            <select
              name="edit"
              value={edit}
              onChange={(e) => set(e.target.value)}
            >
              <option value="set">Set value</option>
              <option value="delete">Delete field</option>
            </select>
          </label>
          {edit === "set" && (
            <label>
              Literal JSON value
              <input name="literal" placeholder='"example"' required />
            </label>
          )}
        </>
      );
    case "jsonl.validate":
      return (
        <>
          {field}
          <label>
            Required type
            <select name="type">
              {["string", "number", "boolean", "object", "array", "null"].map(
                (x) => (
                  <option key={x}>{x}</option>
                ),
              )}
            </select>
          </label>
        </>
      );
    default:
      return null;
  }
}

export function Create({
  c,
  summary,
  blocked = false,
}: {
  c: Cluster;
  summary?: string;
  blocked?: boolean;
}) {
  const [format, type] = useState<Format>("csv"),
    [kind, choose] = useState("csv.filter"),
    [files, setFiles] = useState<File[]>([]),
    [existing, setExisting] = useState(false),
    [dataset, pick] = useState(""),
    [name, rename] = useState(""),
    [step, setStep] = useState(""),
    [problem, error] = useState("");
  const [saved, save] = useState("");
  const attempt = useRef({ request: "", key: "" });
  const source = useRead<{ datasets: Dataset[] }>(
    existing && c.token ? "/v1/datasets" : "",
    c.token,
    c.revision,
    0,
  );
  function reset(f: Format) {
    type(f);
    choose(choices(f)[0]);
    setFiles([]);
    rename("");
    save("");
    pick("");
    error("");
  }
  function selectFiles(list: FileList) {
    const values = Array.from(list);
    setFiles(values);
    save("");
    error("");
    if (values[0]) rename(values[0].name.replace(/\.[^.]+$/, ""));
  }
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!c.token) {
      c.connect();
      return;
    }
    const data = new FormData(e.currentTarget);
    error("");
    try {
      const batchImages =
        !summary && format === "images" && data.get("batch_images") === "on";
      const config = {
        ...(summary
          ? { runtime: "grid.cpu.v1", project_sha256: summary }
          : {
              operation: configure(kind, data),
              ...(batchImages
                ? { partition_profile: "adaptive-images" }
                : {
                    max_records: Number(data.get("records")),
                    checkpoint_records: Number(data.get("checkpoint")),
                  }),
            }),
        policy: {
          priority: Number(data.get("priority")),
          min_cpu: Number(data.get("cpu")),
          min_ram_mib: Number(data.get("ram")),
        },
      };
      let resource = existing ? dataset : saved;
      if (!resource) {
        if (
          !files.length ||
          files.length > (format === "images" ? 256 : 1) ||
          files.some(
            (f) =>
              !types[format][1]
                .split(",")
                .some((x) => f.name.toLowerCase().endsWith(x)),
          )
        )
          throw new Error("Choose files matching the selected dataset type.");
        const form = new FormData();
        files.forEach((f) => form.append("file", f));
        setStep("Uploading dataset…");
        const uploaded = await request(
          "/v1/datasets?" + new URLSearchParams({ format, name }),
          c.token,
          { method: "POST", body: form },
        );
        resource = (await uploaded.json()).id;
        save(resource);
      }
      setStep("Submitting workload…");
      const body = JSON.stringify(
        summary ? { ...config, dataset_id: resource } : config,
      );
      const key = resource + body;
      if (attempt.current.request !== key)
        attempt.current = { request: key, key: crypto.randomUUID() };
      const result = await request(
        summary ? "/v1/workloads" : "/v1/datasets/" + resource + "/jobs",
        c.token,
        {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "Idempotency-Key": attempt.current.key,
          },
          body,
        },
      );
      const { job_id } = await result.json();
      c.refresh();
      location.hash = "workloads/" + job_id;
    } catch (e) {
      error(
        e instanceof SyntaxError
          ? "Enter a valid literal JSON value."
          : message(e),
      );
    } finally {
      setStep("");
    }
  }
  return (
    <form onSubmit={submit}>
      <fieldset className="create" disabled={!!step || blocked}>
        <div className="stack">
          <section className="panel">
            <div className="panelHead">
              <h2>
                <Database />
                Dataset
              </h2>
              <div className="segmented">
                {["Upload", "Existing"].map((x, i) => (
                  <button
                    type="button"
                    key={x}
                    aria-pressed={existing === !!i}
                    onClick={() => {
                      setExisting(!!i);
                      reset("csv");
                    }}
                  >
                    {x}
                  </button>
                ))}
              </div>
            </div>
            <div className="formBody">
              {existing ? (
                <>
                  <label>
                    Managed dataset
                    <select
                      value={dataset}
                      required
                      onChange={(e) => {
                        const item = source.data?.datasets.find(
                          (d) => d.id === e.target.value,
                        );
                        if (item) {
                          reset(item.format as Format);
                          pick(item.id);
                        } else pick("");
                      }}
                    >
                      <option value="">Select a dataset</option>
                      {source.data?.datasets
                        ?.filter((d) => !summary || d.format === "csv")
                        .map((d) => (
                          <option key={d.id} value={d.id}>
                            {d.name} · {d.format} · {bytes(d.size_bytes)}
                          </option>
                        ))}
                    </select>
                  </label>
                  {source.error && <p role="alert">{source.error}</p>}
                  {source.data?.datasets.length === 0 && (
                    <p>No managed datasets found.</p>
                  )}
                </>
              ) : (
                <>
                  <label>
                    Dataset type
                    <select
                      disabled={!!summary}
                      value={format}
                      onChange={(e) => reset(e.target.value as Format)}
                    >
                      {Object.entries(types).map(([k, [name]]) => (
                        <option key={k} value={k}>
                          {name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label
                    className="drop"
                    onDragOver={(e) => e.preventDefault()}
                    onDrop={(e) => {
                      e.preventDefault();
                      if (!step) selectFiles(e.dataTransfer.files);
                    }}
                  >
                    <input
                      key={format}
                      aria-label="Choose dataset files"
                      type="file"
                      accept={types[format][1]}
                      multiple={format === "images"}
                      onChange={(e) => selectFiles(e.target.files!)}
                    />
                    {saved ? <CheckCircle2 /> : <FileUp />}
                    <b>
                      {saved
                        ? "Dataset uploaded"
                        : files.length
                          ? files.length === 1
                            ? files[0].name
                            : files.length + " images"
                          : "Drop files here or browse"}
                    </b>
                    <small>
                      {files.length
                        ? bytes(files.reduce((s, f) => s + f.size, 0))
                        : (format === "images"
                            ? "Up to 256 images"
                            : "One UTF-8 file") +
                          " · " +
                          types[format][1]}
                    </small>
                  </label>
                  <label>
                    Dataset name
                    <input
                      required
                      maxLength={128}
                      value={name}
                      onChange={(e) => rename(e.target.value)}
                      readOnly={!!saved}
                      placeholder="Name this dataset"
                    />
                  </label>
                </>
              )}
            </div>
          </section>
          <section className="panel">
            <div className="panelHead">
              <h2>
                <SlidersHorizontal />
                Processing operation
              </h2>
            </div>
            <div className="formBody">
              {summary ? (
                <>
                  <strong>Signed CSV summary</strong>
                  <p>
                    Calculate count, sum, minimum, maximum and mean for the
                    column specified by this approval.
                  </p>
                  <code>{summary}</code>
                </>
              ) : (
                <>
                  <label>
                    Operation
                    <select
                      value={kind}
                      onChange={(e) => choose(e.target.value)}
                    >
                      {choices(format).map((k) => (
                        <option key={k} value={k}>
                          {operations[k]}
                        </option>
                      ))}
                    </select>
                  </label>
                  <Fields kind={kind} key={kind} />
                  {format !== "images" && (
                    <div className="fields">
                      <label>
                        Records per partition
                        <input
                          type="number"
                          min={1}
                          max={10000}
                          required
                          defaultValue={1000}
                          name="records"
                        />
                      </label>
                      <label>
                        Checkpoint interval
                        <input
                          type="number"
                          name="checkpoint"
                          min={0}
                          max={10000}
                          required
                          defaultValue={500}
                        />
                        <small>
                          Records per batch. 0 disables checkpoints.
                        </small>
                      </label>
                    </div>
                  )}
                </>
              )}
            </div>
          </section>
        </div>
        <section className="panel">
          <div className="panelHead">
            <h2>
              <Cpu />
              Execution settings
            </h2>
          </div>
          <div className="formBody">
            <label>
              Minimum available CPU
              <select name="cpu">
                <option value="10">0.1 core</option>
                <option value="50">0.5 core</option>
                <option value="100">1 core</option>
              </select>
            </label>
            <label>
              Minimum available RAM
              <select name="ram">
                {[64, 128, 256, 512, 1024, 2048, 4096].map((n) => (
                  <option key={n} value={n}>
                    {n} MiB
                  </option>
                ))}
              </select>
            </label>
            <p>
              These requirements filter workers for each partition. Workers
              enforce their own contribution limits.
            </p>
            <label>
              Execution priority
              <input
                type="number"
                name="priority"
                min={0}
                max={100}
                required
                defaultValue={0}
              />
              <small>0–100. Higher priority runs first.</small>
            </label>
            {!summary && format === "images" && (
              <label>
                <input type="checkbox" name="batch_images" />
                Use adaptive batches for small image resizes
              </label>
            )}
            {problem && <p role="alert">{problem}</p>}
            {c.token ? (
              <button className="primary" type="submit">
                <Play />
                {step || "Submit workload"}
              </button>
            ) : (
              <button className="primary" type="button" onClick={c.connect}>
                Connect to submit
              </button>
            )}
            <a href="#workloads" className="button">
              Cancel
            </a>
          </div>
        </section>
      </fieldset>
    </form>
  );
}
