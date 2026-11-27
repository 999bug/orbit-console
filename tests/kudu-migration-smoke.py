import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from http.cookiejar import CookieJar
from pathlib import Path

BASE = os.environ.get("ORBIT_BASE_URL", "http://127.0.0.1:18080").rstrip("/")
ADMIN_PASSWORD = os.environ.get("ORBIT_ADMIN_PASSWORD")
MASTERS = os.environ.get("ORBIT_KUDU_MASTERS", "172.20.78.176:7051,172.20.78.176:7151,172.20.78.176:7251")
WORKER_JAR = os.environ.get("ORBIT_WORKER_JAR", "workers/hadoop-worker/target/hadoop-worker.jar")
WORKER_ID = int(os.environ.get("ORBIT_WORKER_ID", "0") or "0")
TOKEN = "orbit_smoke_" + str(int(time.time())) + "_" + uuid.uuid4().hex[:6]
CREATED_TABLES = []
WORKER_PROCESS = None
WORKER_RECORD = None
CLUSTER = None
TEMP_DIR = None
OPENER = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(CookieJar()))


def call(method, path, body=None, expected=(200,), params=None, timeout=60):
    if params:
        path += "?" + urllib.parse.urlencode(params)
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with OPENER.open(request, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read().decode("utf-8", errors="replace")
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = raw
        if error.code not in expected:
            raise RuntimeError(f"{method} {path} -> {error.code}: {payload}")
        return error.code, payload


def check(name, condition, detail=None):
    if not condition:
        raise RuntimeError(f"FAIL {name}: {detail}")
    print("PASS", name, flush=True)


def login():
    if not ADMIN_PASSWORD:
        raise RuntimeError("ORBIT_ADMIN_PASSWORD is required")
    _, user = call("POST", "/api/auth/login", {"username": "admin", "password": ADMIN_PASSWORD})
    check("admin login", user.get("role") == "admin", user)


def wait_worker(worker_id, timeout=90):
    deadline = time.time() + timeout
    while time.time() < deadline:
        _, worker = call("GET", f"/api/workers/{worker_id}")
        if worker.get("status") == "online":
            return worker
        if WORKER_PROCESS is not None and WORKER_PROCESS.poll() is not None:
            raise RuntimeError(f"worker exited with {WORKER_PROCESS.returncode}")
        time.sleep(0.5)
    raise RuntimeError("worker did not become online")


def setup_worker():
    global WORKER_PROCESS, WORKER_RECORD, WORKER_ID, TEMP_DIR
    if WORKER_ID:
        wait_worker(WORKER_ID)
        return WORKER_ID
    reference_mode = os.environ.get("ORBIT_REFERENCE_WORKER") == "1"
    if not reference_mode and not Path(WORKER_JAR).is_file():
        raise RuntimeError(f"worker jar not found: {WORKER_JAR}")
    name = "smoke-worker-" + TOKEN
    _, WORKER_RECORD = call("POST", "/api/workers", {"name": name, "capabilities": ["kudu"]}, expected=(201,))
    WORKER_ID = WORKER_RECORD["id"]
    TEMP_DIR = tempfile.TemporaryDirectory(prefix="orbit-kudu-smoke-")
    log_path = Path(TEMP_DIR.name) / "worker.log"
    log_file = log_path.open("wb")
    env = os.environ.copy()
    env.update({
        "ORBIT_WORKER_SERVER": BASE,
        "ORBIT_WORKER_ENROLLMENT_TOKEN": WORKER_RECORD["enrollment_token"],
        "ORBIT_WORKER_NAME": name,
        "ORBIT_WORKER_STATE_FILE": str(Path(TEMP_DIR.name) / "worker-state.json"),
        "ORBIT_WORKER_POLL_INTERVAL": "500ms",
        "KUDU_REFERENCE_URL": os.environ.get("KUDU_REFERENCE_URL", "http://172.20.78.176:8088"),
    })
    command = [sys.executable, str(Path(__file__).with_name("kudu-reference-worker.py"))] if reference_mode else ["java", "-jar", WORKER_JAR]
    WORKER_PROCESS = subprocess.Popen(command, env=env, stdout=log_file, stderr=subprocess.STDOUT)
    log_file.close()
    wait_worker(WORKER_ID)
    check("reference worker enrollment and heartbeat" if reference_mode else "worker enrollment and heartbeat", True)
    return WORKER_ID


def setup_cluster():
    global CLUSTER
    _, CLUSTER = call("POST", "/api/clusters", {
        "name": "smoke-cluster-" + TOKEN,
        "type": "kudu",
        "enabled": True,
        "config": {
            "masters": MASTERS,
            "operation_timeout_ms": 30000,
            "admin_timeout_ms": 60000,
            "connect_timeout_ms": 10000,
            "web_ui_enabled": True,
            "web_ui_port_offset": 1000,
            "web_ui_scheme": "http",
            "web_ui_base_urls": [],
        },
    }, expected=(201,))
    return CLUSTER["id"]


def run_job(operation, payload, expect="success", timeout=240):
    body = {
        "cluster_id": CLUSTER["id"],
        "operation": operation,
        "payload": payload,
        "idempotency_key": operation + "-" + uuid.uuid4().hex,
    }
    _, job = call("POST", f"/api/workers/{WORKER_ID}/jobs", body, expected=(202,))
    deadline = time.time() + timeout
    while time.time() < deadline:
        _, current = call("GET", f"/api/jobs/{job['id']}")
        if current.get("status") in ("success", "failed", "canceled"):
            if expect != "any":
                check(operation + " job " + expect, current["status"] == expect, current)
            return current
        time.sleep(0.25)
    raise RuntimeError(f"job timed out: {job['id']}")


def result(job):
    value = job.get("result")
    if isinstance(value, str):
        return json.loads(value)
    return value


def create_table(name, columns=None, hash_partitions=None, range_columns=None, range_partitions=None):
    CREATED_TABLES.append(name)
    effective_columns = columns or [{"name": "id", "type": "INT32", "key": True, "nullable": False}]
    effective_hash = hash_partitions
    if effective_hash is None and not range_columns:
        primary_key = next(column["name"] for column in effective_columns if column.get("key"))
        effective_hash = [{"columns": [primary_key], "buckets": 2, "seed": 0}]
    payload = {
        "name": name,
        "numReplicas": 1,
        "owner": "orbit-smoke",
        "comment": "temporary Kudu migration smoke table",
        "columns": effective_columns,
        "hashPartitions": effective_hash or [],
        "rangePartitionColumns": range_columns or [],
        "rangePartitions": range_partitions or [],
        "extraConfigs": {},
    }
    run_job("kudu.table.create", payload)
    check("create " + name, True)


def query(table, **request):
    job = run_job("kudu.table.query", {"table": table, **request})
    return result(job)


def mutate(table, op, rows):
    return result(run_job("kudu.rows.mutate", {"table": table, "op": op, "rows": rows, "stopOnError": False}))


def drop_table(table):
    run_job("kudu.table.drop", {"table": table, "confirm": table})
    if table in CREATED_TABLES:
        CREATED_TABLES.remove(table)


def basic_crud():
    table = TOKEN + ".types"
    columns = [
        {"name": "id", "type": "INT32", "key": True, "nullable": False},
        {"name": "c_i8", "type": "INT8", "nullable": True},
        {"name": "c_i16", "type": "INT16", "nullable": True},
        {"name": "c_i64", "type": "INT64", "nullable": True},
        {"name": "c_str", "type": "STRING", "nullable": True},
        {"name": "c_vch", "type": "VARCHAR", "length": 32, "nullable": True},
        {"name": "c_bool", "type": "BOOL", "nullable": True},
        {"name": "c_f", "type": "FLOAT", "nullable": True},
        {"name": "c_d", "type": "DOUBLE", "nullable": True},
        {"name": "c_dec", "type": "DECIMAL", "precision": 12, "scale": 2, "nullable": True},
        {"name": "c_date", "type": "DATE", "nullable": True},
        {"name": "c_ts", "type": "UNIXTIME_MICROS", "nullable": True},
        {"name": "c_bin", "type": "BINARY", "nullable": True},
    ]
    create_table(table, columns, [{"columns": ["id"], "buckets": 2, "seed": 0}])
    detail = result(run_job("kudu.table.describe", {"table": table}))
    check("describe all types and hash partition", len(detail["columns"]) == 13 and detail["partition"]["hashPartitions"][0]["buckets"] == 2, detail)
    first = {
        "id": 1, "c_i8": -8, "c_i16": 1600, "c_i64": 9007199254740993,
        "c_str": "hello", "c_vch": "varchar", "c_bool": True, "c_f": 1.5,
        "c_d": 2.25, "c_dec": "1234.56", "c_date": "2026-10-28",
        "c_ts": 1792478019006002, "c_bin": "aGVsbG8=",
    }
    second = {"id": 2, "c_str": "world", "c_dec": "0.01", "c_bool": False}
    inserted = mutate(table, "INSERT", [first, second])
    check("insert all Kudu types", inserted["applied"] == 2 and inserted["failed"] == 0, inserted)
    partial = run_job("kudu.rows.mutate", {"table": table, "op": "INSERT", "rows": [{"id": 1}, {"id": 1}], "stopOnError": False}, expect="failed")
    partial_result = result(partial).get("mutation", result(partial))
    check("partial mutation error accounting", partial_result.get("applied") == 0 and partial_result.get("failed") == 2, partial_result)
    data = query(table, limit=10)
    rows = {row["id"]: row for row in data["rows"]}
    check("INT64 and micros preserve precision", rows[1]["c_i64"] == "9007199254740993" and str(rows[1]["c_ts"]) == "1792478019006002", rows[1])
    check("decimal date binary and null", rows[1]["c_dec"] == "1234.56" and rows[1]["c_date"] == "2026-10-28" and rows[1]["c_bin"] == "aGVsbG8=" and rows[2]["c_i8"] is None, rows)
    for name, filters, expected in [
        ("EQ", [{"column": "id", "op": "EQ", "value": 2}], 1),
        ("IN", [{"column": "id", "op": "IN", "values": [1, 2]}], 2),
        ("PREFIX", [{"column": "c_str", "op": "PREFIX", "value": "hel"}], 1),
        ("NE", [{"column": "c_i8", "op": "NE", "value": 1}], 1),
        ("IS_NULL", [{"column": "c_i8", "op": "IS_NULL"}], 1),
    ]:
        filtered = query(table, filters=filters, limit=10)
        check("filter " + name, filtered["returned"] == expected, filtered)
    check("update row", mutate(table, "UPDATE", [{"id": 2, "c_str": "updated"}])["applied"] == 1)
    check("delete row", mutate(table, "DELETE", [{"id": 2}])["applied"] == 1)
    bulk = [{"id": 1000 + index, "c_str": f"row-{index:04d}", "c_i64": index} for index in range(120)]
    check("bulk upsert", mutate(table, "UPSERT", bulk)["applied"] == 120)
    seen = []
    offset = 0
    while True:
        page = query(table, columns=["id"], limit=100, offset=offset)
        seen.extend(row["id"] for row in page["rows"])
        if not page["hasNext"]:
            break
        offset += 100
    check("pagination covers all rows", len(seen) == 121 and len(set(seen)) == 121, len(seen))
    run_job("kudu.table.columns.add", {"table": table, "column": {"name": "added", "type": "STRING", "nullable": True, "defaultValue": "dflt"}})
    detail = result(run_job("kudu.table.describe", {"table": table}))
    check("add column", any(column["name"] == "added" for column in detail["columns"]))
    run_job("kudu.table.columns.drop", {"table": table, "column": "added"})
    renamed = TOKEN + ".types_renamed"
    run_job("kudu.table.rename", {"table": table, "newName": renamed})
    CREATED_TABLES.remove(table)
    CREATED_TABLES.append(renamed)
    check("rename table", result(run_job("kudu.table.describe", {"table": renamed}))["name"] == renamed)
    wrong_drop = run_job("kudu.table.drop", {"table": renamed, "confirm": "wrong"}, expect="failed")
    check("drop requires exact confirmation", "confirm" in str(wrong_drop).lower(), wrong_drop)
    wrong_truncate = run_job("kudu.table.truncate", {"table": renamed, "confirm": "wrong", "acknowledge": True}, expect="failed")
    check("truncate requires exact confirmation", "confirm" in str(wrong_truncate).lower(), wrong_truncate)
    run_job("kudu.table.truncate", {"table": renamed, "confirm": renamed, "acknowledge": True, "max_rows": 50})
    remaining = query(renamed, limit=500)["returned"]
    check("truncate honors pre-delete maxRows", remaining == 71, remaining)
    system_drop = run_job("kudu.table.drop", {"table": "kudu.system.schema", "confirm": "kudu.system.schema"}, expect="failed")
    check("system table write protection", "system" in str(system_drop).lower(), system_drop)
    unsupported = run_job("kudu.table.replicas", {"table": renamed, "replicas": 3}, expect="failed")
    check("replica change reports unsupported", "UNSUPPORTED" in str(unsupported), unsupported)
    return renamed


def range_partition():
    table = TOKEN + ".range"
    create_table(table, range_columns=["id"], range_partitions=[{"lower": {"id": 0}, "upper": {"id": 100}}])
    detail = result(run_job("kudu.table.describe", {"table": table}))
    check("range partition detail", detail["partition"]["rangeColumns"] == ["id"] and detail["partition"]["rangeBounds"], detail.get("partition"))


def maintenance():
    prefix = TOKEN + ".pre_"
    for suffix in ("a", "b"):
        create_table(prefix + suffix)
    wrong_batch = run_job("kudu.tables.drop", {"mode": "PREFIX", "value": prefix, "confirm": "wrong", "acknowledge": True}, expect="failed")
    check("batch drop requires exact confirmation", "confirm" in str(wrong_batch).lower(), wrong_batch)
    run_job("kudu.tables.drop", {"mode": "PREFIX", "value": prefix, "confirm": prefix, "acknowledge": True})
    listing = result(run_job("kudu.tables.list", {}))
    names = [table["name"] for group in listing.get("dbs", []) for table in group.get("tables", [])]
    check("prefix tables removed", not any(name.startswith(prefix) for name in names), names[:5])
    CREATED_TABLES[:] = [name for name in CREATED_TABLES if not name.startswith(prefix)]

    suffix = ".suf"
    for ending in ("_a", "_b"):
        create_table(TOKEN + ending + suffix)
    run_job("kudu.tables.drop", {"mode": "SUFFIX", "value": suffix, "confirm": suffix, "acknowledge": True})
    listing = result(run_job("kudu.tables.list", {}))
    names = [table["name"] for group in listing.get("dbs", []) for table in group.get("tables", [])]
    check("suffix tables removed", not any(name.startswith(TOKEN) and name.endswith(suffix) for name in names), names[:5])
    CREATED_TABLES[:] = [name for name in CREATED_TABLES if not (name.startswith(TOKEN) and name.endswith(suffix))]

    database = TOKEN + "_db"
    create_table(database + ".a")
    create_table(database + ".b")
    run_job("kudu.tables.drop", {"mode": "DB", "value": database, "confirm": database, "acknowledge": True})
    listing = result(run_job("kudu.tables.list", {}))
    names = [table["name"] for group in listing.get("dbs", []) for table in group.get("tables", [])]
    check("database tables removed", not any(name.startswith(database + ".") for name in names), names[:5])
    CREATED_TABLES[:] = [name for name in CREATED_TABLES if not name.startswith(database + ".")]


def test_actions_and_schedule():
    table = TOKEN + ".ops"
    create_table(table)
    mutate(table, "INSERT", [{"id": index} for index in range(10)])
    actions = {
        "delete_rows": True, "delete_count": 3, "add_rows": True, "add_count": 4,
        "add_column": True, "column_type": "STRING", "column_mode": "REPLACE",
    }
    tested = result(run_job("kudu.test.run", {"tables": [table], "actions": actions}))
    check("test actions fixed-order result", tested["tables"][0]["deleted"] == 3 and tested["tables"][0]["added"] == 4, tested)
    detail = result(run_job("kudu.table.describe", {"table": table}))
    check("test action added nullable column", any(column["name"].startswith("bk_test_") and column["nullable"] for column in detail["columns"]), detail["columns"])
    check("test action row count", query(table, limit=100)["returned"] == 11)

    schedule_payload = {
        "name": "smoke-schedule-" + TOKEN,
        "cluster_id": CLUSTER["id"],
        "enabled": False,
        "interval_seconds": 60,
        "max_runs": 1,
        "end_at_ms": int((time.time() + 600) * 1000),
        "tables": [table],
        "actions": {"delete_rows": False, "delete_count": 1, "add_rows": True, "add_count": 1, "add_column": False, "column_type": "INT32", "column_mode": "ONCE"},
    }
    _, schedule = call("POST", "/api/kudu/test-schedules", schedule_payload, expected=(200, 201))
    schedule_id = schedule["id"]
    _, toggled = call("POST", f"/api/kudu/test-schedules/{schedule_id}/toggle", {"enabled": True})
    check("schedule toggle", toggled["enabled"] is True, toggled)
    call("POST", f"/api/kudu/test-schedules/{schedule_id}/toggle", {"enabled": False})
    _, immediate = call("POST", f"/api/kudu/test-schedules/{schedule_id}/run", expected=(200, 202))
    if immediate.get("operation"):
        deadline = time.time() + 180
        while time.time() < deadline:
            _, job = call("GET", f"/api/jobs/{immediate['id']}")
            if job.get("status") in ("success", "failed", "canceled"):
                check("schedule runNow", job["status"] == "success", job)
                break
            time.sleep(0.25)
        else:
            raise RuntimeError("schedule runNow timed out")
    _, runs = call("GET", f"/api/kudu/test-schedules/{schedule_id}/runs")
    if isinstance(runs, dict):
        runs = runs.get("runs", [])
    check("schedule history", bool(runs), runs)
    call("DELETE", f"/api/kudu/test-schedules/{schedule_id}")
    check("schedule delete", True)


def compare_tables():
    left = TOKEN + ".cmp_l"
    right = TOKEN + ".cmp_r"
    columns = [
        {"name": "id", "type": "INT32", "key": True, "nullable": False},
        {"name": "value", "type": "STRING", "nullable": True},
    ]
    create_table(left, columns)
    create_table(right, columns)
    mutate(left, "INSERT", [{"id": 1, "value": "a"}, {"id": 2, "value": "b"}, {"id": 3, "value": "c"}])
    mutate(right, "INSERT", [{"id": 1, "value": "a"}, {"id": 2, "value": "b"}, {"id": 4, "value": "d"}])
    payload = {
        "mode": "TABLE", "left_table": left, "right_table": right, "compare_data": True,
        "max_rows": 1000, "sample_limit": 5, "target_cluster_id": CLUSTER["id"],
    }
    compared = result(run_job("kudu.compare.run", payload))
    check("table compare detects data diff", compared["schemaEqual"] is True and compared["consistent"] is False, compared)
    check("table compare counts", compared["data"]["matched"] == 2 and compared["data"]["missing"] == 1 and compared["data"]["extra"] == 1, compared["data"])
    mutate(right, "DELETE", [{"id": 4}])
    mutate(right, "INSERT", [{"id": 3, "value": "c"}])
    compared = result(run_job("kudu.compare.run", payload))
    check("table compare consistent", compared["consistent"] is True and compared["data"]["matched"] == 3, compared)
    schema_diff = TOKEN + ".cmp_schema"
    create_table(schema_diff, columns + [{"name": "extra", "type": "INT32", "nullable": True}])
    compared = result(run_job("kudu.compare.run", {**payload, "right_table": schema_diff, "compare_data": False}))
    check("table compare schema diff", compared["schemaEqual"] is False and compared["columnDiffs"], compared)

    left_db = TOKEN + "_cmp_l"
    right_db = TOKEN + "_cmp_r"
    create_table(left_db + ".same", columns)
    create_table(right_db + ".same", columns)
    mutate(left_db + ".same", "INSERT", [{"id": 1, "value": "x"}])
    mutate(right_db + ".same", "INSERT", [{"id": 1, "value": "x"}])
    batch_payload = {
        "mode": "DATABASE", "left_db": left_db, "right_db": right_db, "compare_data": True,
        "max_rows": 1000, "sample_limit": 5, "target_cluster_id": CLUSTER["id"],
    }
    batch = result(run_job("kudu.compare.run", batch_payload))
    check("database compare pairs short names", batch["allConsistent"] is True and len(batch["items"]) == 1, batch)
    create_table(left_db + ".only_left", columns)
    create_table(right_db + ".only_right", columns)
    batch = result(run_job("kudu.compare.run", batch_payload))
    states = {(item.get("leftTable") or item.get("rightTable")).rsplit(".", 1)[-1]: item["state"] for item in batch["items"]}
    check("database compare reports missing tables", states.get("only_left") == "MISSING_IN_RIGHT" and states.get("only_right") == "MISSING_IN_LEFT" and batch["allConsistent"] is False, batch)

    prefix_left = TOKEN + "_prefix_l"
    prefix_right = "restore_" + prefix_left
    create_table(prefix_left + ".same", columns)
    create_table(prefix_right + ".same", columns)
    mutate(prefix_left + ".same", "INSERT", [{"id": 1, "value": "x"}])
    mutate(prefix_right + ".same", "INSERT", [{"id": 1, "value": "x"}])
    batch = result(run_job("kudu.compare.run", {
        "mode": "PREFIX", "left_db": prefix_left, "prefix": "restore_", "compare_data": True,
        "max_rows": 1000, "sample_limit": 5, "target_cluster_id": CLUSTER["id"],
    }))
    check("prefix compare maps restored database", batch["allConsistent"] is True and len(batch["items"]) == 1, batch)


def reference_parity_checks():
    reference = os.environ.get("KUDU_REFERENCE_URL")
    if not reference or os.environ.get("ORBIT_SKIP_REFERENCE_PARITY") == "1":
        return
    import importlib.util

    path = Path(__file__).with_name("kudu-reference-parity.py")
    spec = importlib.util.spec_from_file_location("kudu_reference_parity", path)
    parity = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(parity)
    parity.BASE = BASE
    parity.REFERENCE = reference.rstrip("/")
    parity.CLUSTER_ID = CLUSTER["id"]
    parity.WORKER_ID = WORKER_ID
    parity.PASSWORD = ADMIN_PASSWORD
    parity.main()


def ui_checks():
    ui_base = os.environ.get("ORBIT_UI_BASE_URL")
    if not ui_base:
        return
    from playwright.sync_api import expect, sync_playwright

    output = Path("tests/.tmp-control/kudu-ui")
    output.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True)
        page = browser.new_page(viewport={"width": 1600, "height": 1000})
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))

        def record_console(message):
            if message.type != "error":
                return
            location = message.location.get("url", "")
            if "Failed to load resource" in message.text and location.endswith("/api/auth/me"):
                return
            errors.append(message.text)

        page.on("console", record_console)
        page.goto(ui_base.rstrip("/") + "/login")
        page.get_by_label("用户名").fill("admin")
        page.get_by_label("密码", exact=True).fill(ADMIN_PASSWORD)
        page.get_by_role("button", name="登录", exact=True).click()
        page.wait_for_url("**/dashboard")

        page.goto(ui_base.rstrip("/") + "/kudu")
        expect(page.locator(".page-header__title")).to_have_text("Kudu 工作台")
        expect(page.get_by_role("button", name="批量删除", exact=False)).to_be_visible()
        page.get_by_role("button", name="批量删除", exact=False).click()
        expect(page.get_by_text("按前缀删除", exact=True).last).to_be_visible()
        expect(page.get_by_text("按后缀删除", exact=True).last).to_be_visible()
        page.keyboard.press("Escape")
        expect(page.get_by_role("button", name="新建表", exact=False)).to_be_visible()
        page.get_by_role("button", name="新建表", exact=False).click()
        dialog = page.get_by_role("dialog")
        expect(dialog).to_be_visible()
        dialog_text = dialog.inner_text()
        check("create table advanced UI", all(word in dialog_text for word in ("Hash", "Range", "编码", "压缩", "DDL")), dialog_text)
        dialog.get_by_role("button", name="取消", exact=True).click()
        page.screenshot(path=str(output / "workbench.png"), full_page=True)

        page.goto(ui_base.rstrip("/") + "/kudu/compare")
        expect(page.locator(".page-header__title")).to_contain_text("表比对")
        body = page.locator("body").inner_text()
        check("compare modes and limits UI", all(word in body for word in ("单表", "按逻辑库", "按恢复前缀", "比对数据", "最大扫描行数", "差异样本数")), body[:2000])
        page.screenshot(path=str(output / "compare.png"), full_page=True)

        page.goto(ui_base.rstrip("/") + "/kudu/jobs")
        expect(page.locator(".page-header__title")).to_contain_text("任务中心")
        expect(page.get_by_text("进度", exact=True).first).to_be_visible()
        page.screenshot(path=str(output / "jobs.png"), full_page=True)

        page.goto(ui_base.rstrip("/") + "/kudu/test-ops")
        expect(page.locator(".page-header__title")).to_contain_text("测试调度")
        body = page.locator("body").inner_text()
        check("test actions UI", all(word in body for word in ("删除随机行", "添加测试列", "添加生成行", "新建调度")), body[:2000])
        page.screenshot(path=str(output / "test-ops.png"), full_page=True)

        page.set_viewport_size({"width": 390, "height": 844})
        page.goto(ui_base.rstrip("/") + "/kudu")
        expect(page.locator(".page-header__title")).to_have_text("Kudu 工作台")
        expect(page.get_by_role("table").first).to_be_visible()
        overflow = page.evaluate("document.documentElement.scrollWidth > window.innerWidth + 1")
        check("mobile layout avoids page overflow", not overflow, overflow)
        page.screenshot(path=str(output / "workbench-mobile.png"), full_page=True)
        check("UI runtime errors", not errors, errors)
        browser.close()


def cleanup():
    try:
        listing = result(run_job("kudu.tables.list", {}, timeout=120))
        names = [table["name"] for group in listing.get("dbs", []) for table in group.get("tables", []) if TOKEN in table["name"]]
    except Exception:
        names = list(CREATED_TABLES)
    for name in names:
        try:
            drop_table(name)
        except Exception as error:
            print("WARN cleanup", name, error, flush=True)
    check("temporary tables cleaned", not names or all(name not in CREATED_TABLES for name in names), names)


def shutdown():
    if WORKER_PROCESS is not None:
        WORKER_PROCESS.terminate()
        try:
            WORKER_PROCESS.wait(timeout=15)
        except subprocess.TimeoutExpired:
            WORKER_PROCESS.kill()
            WORKER_PROCESS.wait(timeout=5)
    if WORKER_RECORD is not None:
        try:
            call("DELETE", f"/api/workers/{WORKER_RECORD['id']}")
        except Exception as error:
            print("WARN worker cleanup", error, flush=True)
    if CLUSTER is not None:
        try:
            call("DELETE", f"/api/clusters/{CLUSTER['id']}")
        except Exception as error:
            print("WARN cluster cleanup", error, flush=True)
    if TEMP_DIR is not None:
        TEMP_DIR.cleanup()


def main():
    login()
    setup_worker()
    try:
        setup_cluster()
        run_job("kudu.cluster.test", {})
        check("cluster connectivity", True)
        if os.environ.get("ORBIT_UI_ONLY") == "1":
            ui_checks()
            print("ALL KUDU UI SMOKE TESTS PASSED", flush=True)
            return
        reference_parity_checks()
        if os.environ.get("ORBIT_SKIP_BASIC_CRUD") != "1":
            basic_crud()
        range_partition()
        maintenance()
        test_actions_and_schedule()
        compare_tables()
        ui_checks()
        print("ALL KUDU MIGRATION SMOKE TESTS PASSED", flush=True)
    finally:
        try:
            if CLUSTER is not None:
                cleanup()
        finally:
            shutdown()


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("SMOKE FAILED:", error, file=sys.stderr, flush=True)
        raise
