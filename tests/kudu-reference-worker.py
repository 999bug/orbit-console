import json
import os
import platform
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

BASE = os.environ.get("ORBIT_WORKER_SERVER", "").rstrip("/")
TOKEN = os.environ.get("ORBIT_WORKER_ENROLLMENT_TOKEN", "")
NAME = os.environ.get("ORBIT_WORKER_NAME", "reference-smoke-worker")
REFERENCE = os.environ.get("KUDU_REFERENCE_URL", "http://172.20.78.176:8088").rstrip("/")
STATE = os.environ.get("ORBIT_WORKER_STATE_FILE", "")
TERMINAL = {"SUCCEEDED", "FAILED", "CANCELED", "CANCELLED"}


def call(method, url, body=None, headers=None, timeout=90):
    data = json.dumps(body, ensure_ascii=False).encode("utf-8") if body is not None else None
    request_headers = dict(headers or {})
    if data is not None:
        request_headers["Content-Type"] = "application/json"
    request = urllib.request.Request(url, data=data, headers=request_headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read().decode("utf-8", errors="replace")
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = raw
        return error.code, payload


def orbit(method, path, body=None, worker_token=None):
    headers = {"X-Worker-Token": worker_token} if worker_token else {}
    status, payload = call(method, BASE + path, body, headers)
    if status >= 400:
        raise RuntimeError(f"Orbit {method} {path} -> {status}: {payload}")
    return status, payload


def reference(method, path, body=None, params=None, allow_error=False):
    if params:
        path += "?" + urllib.parse.urlencode(params)
    for attempt in range(6):
        status, payload = call(method, REFERENCE + path, body)
        missing_table = status == 404 and path.startswith("/api/table") and isinstance(payload, dict) and payload.get("code") == "TABLE_NOT_FOUND"
        transient_read = method == "GET" and status in (502, 503, 504)
        if (missing_table or transient_read) and attempt < 5:
            time.sleep(0.5 if missing_table else 1.0)
            continue
        if status >= 400 and not allow_error:
            raise RuntimeError(f"Reference {method} {path} -> {status}: {payload}")
        return status, payload
    return status, payload


def error_result(code, message):
    return {"status": "failed", "result": {"code": code, "message": message, "retryable": False}, "error": f"{code}: {message}"}


def progress(worker_token, job, processed=0, deleted=0, failed=0, total=0, message=""):
    _, response = orbit("PATCH", f"/api/worker/jobs/{job['id']}/progress", {
        "dispatch_token": job["dispatch_token"],
        "processed": processed,
        "deleted": deleted,
        "failed": failed,
        "total_estimate": total,
        "message": message,
    }, worker_token)
    return bool(response.get("cancel_requested"))


def wait_reference_job(worker_token, job, path, params, body, kind):
    _, current = reference("POST", path, body, params)
    source_id = current["id"]
    progress(worker_token, job, message=f"{kind} 已提交")
    while True:
        _, current = reference("GET", "/api/jobs/" + source_id)
        state = str(current.get("state", "")).upper()
        processed = int(current.get("processed") or 0)
        deleted = int(current.get("deleted") or 0)
        failed = int(current.get("failed") or 0)
        total = int(current.get("totalEstimate") or 0)
        if progress(worker_token, job, processed, deleted, failed, total, current.get("message") or kind):
            try:
                reference("POST", "/api/jobs/" + source_id + "/cancel", {})
            except Exception:
                pass
            return {"status": "canceled", "result": {"code": "JOB_CANCELED", "message": "job was canceled"}, "error": "JOB_CANCELED"}
        if state in TERMINAL:
            return state, current
        time.sleep(0.4)


def wait_compare(worker_token, job, request):
    _, created = reference("POST", "/api/compare", request)
    source_id = created["id"]
    progress(worker_token, job, message="表比对已提交")
    while True:
        _, current = reference("GET", "/api/compare/" + source_id)
        state = str(current.get("state", "")).upper()
        processed = int(current.get("leftScanned") or 0) + int(current.get("rightScanned") or 0)
        if progress(worker_token, job, processed=processed, total=int(request.get("maxRows") or 0) * 2, message=current.get("message") or "表比对"):
            try:
                reference("POST", "/api/compare/" + source_id + "/cancel")
            except Exception:
                pass
            return {"status": "canceled", "result": {"code": "JOB_CANCELED", "message": "job was canceled"}, "error": "JOB_CANCELED"}
        if state in TERMINAL:
            return state, current
        time.sleep(0.4)


def camel_actions(actions):
    return {
        "deleteRows": bool(actions.get("delete_rows", actions.get("deleteRows"))),
        "deleteCount": actions.get("delete_count", actions.get("deleteCount", 5)),
        "addRows": bool(actions.get("add_rows", actions.get("addRows"))),
        "addCount": actions.get("add_count", actions.get("addCount", 5)),
        "addColumn": bool(actions.get("add_column", actions.get("addColumn"))),
        "columnType": actions.get("column_type", actions.get("columnType", "STRING")),
        "columnMode": actions.get("column_mode", actions.get("columnMode", "REPLACE")),
    }


def execute(worker_token, job):
    operation = job["operation"]
    payload = (job.get("payload") or {}).get("request") or {}
    progress(worker_token, job, message=operation)
    if operation == "kudu.cluster.test":
        _, listing = reference("GET", "/api/tables")
        return {"status": "success", "result": {"ok": True, "tableCount": listing.get("totalTables", 0), "elapsedMs": 0}}
    if operation == "kudu.cluster.status":
        _, status = reference("GET", "/api/cluster/status")
        return {"status": "success", "result": status}
    if operation == "kudu.tables.list":
        return {"status": "success", "result": reference("GET", "/api/tables")[1]}
    if operation == "kudu.table.describe":
        return {"status": "success", "result": reference("GET", "/api/table", params={"table": payload["table"]})[1]}
    if operation == "kudu.table.query":
        body = {key: value for key, value in payload.items() if key != "table"}
        return {"status": "success", "result": reference("POST", "/api/table/query", body, {"table": payload["table"]})[1]}
    if operation == "kudu.table.create":
        reference("POST", "/api/table/create", payload)
        return {"status": "success", "result": {"table": payload["name"]}}
    if operation == "kudu.table.drop":
        reference("POST", "/api/table/drop", {"confirm": payload.get("confirm")}, {"table": payload["table"]})
        return {"status": "success", "result": {"table": payload["table"], "dropped": True}}
    if operation == "kudu.table.rename":
        reference("POST", "/api/table/rename", {"table": payload["table"], "newName": payload["newName"]}, {"table": payload["table"]})
        return {"status": "success", "result": {"table": payload["table"], "newName": payload["newName"]}}
    if operation == "kudu.table.columns.add":
        reference("POST", "/api/table/columns/add", payload["column"], {"table": payload["table"]})
        return {"status": "success", "result": {"table": payload["table"], "column": payload["column"]["name"]}}
    if operation == "kudu.table.columns.drop":
        reference("POST", "/api/table/columns/drop", {"table": payload["table"], "column": payload["column"]}, {"table": payload["table"]})
        return {"status": "success", "result": {"table": payload["table"], "column": payload["column"]}}
    if operation == "kudu.rows.mutate":
        body = {key: value for key, value in payload.items() if key != "table"}
        status, result = reference("POST", "/api/table/rows", body, {"table": payload["table"]}, allow_error=True)
        if status >= 400:
            return error_result(result.get("code", "KUDU_ERROR"), result.get("message", str(result)))
        if result.get("failed", 0):
            return {"status": "failed", "result": {"error": {"code": "MUTATION_PARTIAL_FAILURE", "message": "partial mutation failure"}, "mutation": result}, "error": "MUTATION_PARTIAL_FAILURE"}
        return {"status": "success", "result": result}
    if operation == "kudu.table.truncate":
        max_rows = int(payload.get("max_rows", payload.get("maxRows", 0)) or 0)
        if max_rows > 0:
            detail = reference("GET", "/api/table", params={"table": payload["table"]})[1]
            keys = detail["primaryKey"]
            deleted = 0
            failed = 0
            processed = 0
            offset = 0
            while processed < max_rows:
                limit = min(500, max_rows - processed)
                page = reference("POST", "/api/table/query", {"columns": keys, "limit": limit, "offset": offset}, {"table": payload["table"]})[1]
                if not page.get("rows"):
                    break
                mutation = reference("POST", "/api/table/rows", {"op": "DELETE", "rows": page["rows"], "stopOnError": False}, {"table": payload["table"]})[1]
                deleted += int(mutation.get("applied") or 0)
                failed += int(mutation.get("failed") or 0)
                processed += len(page["rows"])
                offset += len(page["rows"])
                if progress(worker_token, job, processed, deleted, failed, max_rows, "按上限清空表"):
                    return {"status": "canceled", "result": {"code": "JOB_CANCELED", "message": "job was canceled"}, "error": "JOB_CANCELED"}
            result = {"type": "TRUNCATE", "requested": processed, "processed": processed, "deleted": deleted, "failed": failed, "total_estimate": max_rows, "errors": []}
            return {"status": "success" if failed == 0 else "failed", "result": result, "error": None if failed == 0 else "partial truncate failure"}
        state, source = wait_reference_job(worker_token, job, "/api/jobs/truncate", {"table": payload["table"]}, {"confirm": payload.get("confirm"), "acknowledge": payload.get("acknowledge", True)}, "清空表")
        if isinstance(state, dict):
            return state
        result = {"type": "TRUNCATE", "requested": source.get("totalEstimate", 0), "processed": source.get("processed", 0), "deleted": source.get("deleted", 0), "failed": source.get("failed", 0), "total_estimate": source.get("totalEstimate", 0), "errors": []}
        status = "success" if state == "SUCCEEDED" else "canceled" if state in ("CANCELED", "CANCELLED") else "failed"
        return {"status": status, "result": result, "error": source.get("message") if status != "success" else None}
    if operation == "kudu.tables.drop":
        mode = str(payload["mode"]).upper()
        path = {"DB": "drop-db", "PREFIX": "drop-prefix", "SUFFIX": "drop-suffix"}[mode]
        field = {"DB": "db", "PREFIX": "prefix", "SUFFIX": "suffix"}[mode]
        state, source = wait_reference_job(worker_token, job, "/api/jobs/" + path, {field: payload["value"]}, {"confirm": payload.get("confirm"), "acknowledge": payload.get("acknowledge", True)}, "批量删表")
        if isinstance(state, dict):
            return state
        result = {"type": "DROP_" + mode, "requested": source.get("totalEstimate", 0), "processed": source.get("processed", 0), "deleted": source.get("deleted", 0), "failed": source.get("failed", 0), "total_estimate": source.get("totalEstimate", 0), "errors": []}
        status = "success" if state == "SUCCEEDED" else "canceled" if state in ("CANCELED", "CANCELLED") else "failed"
        return {"status": status, "result": result, "error": source.get("message") if status != "success" else None}
    if operation == "kudu.test.run":
        request = {"tables": payload["tables"], "actions": camel_actions(payload["actions"])}
        state, source = wait_reference_job(worker_token, job, "/api/test/run", None, request, "测试动作")
        if isinstance(state, dict):
            return state
        count = max(1, len(payload["tables"]))
        tables = [{"table": table, "deleted": int(source.get("deleted") or 0) // count, "added": int(request["actions"]["addCount"] or 0) if request["actions"]["addRows"] else 0, "column": "bk_test_reference" if request["actions"]["addColumn"] else None, "failed": int(source.get("failed") or 0), "message": source.get("message")} for table in payload["tables"]]
        status = "success" if state == "SUCCEEDED" else "canceled" if state in ("CANCELED", "CANCELLED") else "failed"
        return {"status": status, "result": {"tables": tables}, "error": source.get("message") if status != "success" else None}
    if operation == "kudu.compare.run":
        request = {
            "mode": str(payload.get("mode", "table")).lower(),
            "leftTable": payload.get("left_table", payload.get("leftTable")),
            "rightTable": payload.get("right_table", payload.get("rightTable")),
            "leftDb": payload.get("left_db", payload.get("leftDb")),
            "rightDb": payload.get("right_db", payload.get("rightDb")),
            "prefix": payload.get("prefix"),
            "compareData": payload.get("compare_data", payload.get("compareData", True)),
            "maxRows": payload.get("max_rows", payload.get("maxRows", 200000)),
            "sampleLimit": payload.get("sample_limit", payload.get("sampleLimit", 10)),
        }
        state, source = wait_compare(worker_token, job, request)
        if isinstance(state, dict):
            return state
        return {"status": "success" if state == "SUCCEEDED" else "failed", "result": source.get("result"), "error": source.get("message") if state != "SUCCEEDED" else None}
    if operation == "kudu.table.replicas":
        status, body = reference("POST", "/api/table/replicas", {"replicas": payload.get("replicas")}, {"table": payload["table"]}, allow_error=True)
        code = body.get("code", "UNSUPPORTED") if isinstance(body, dict) else "UNSUPPORTED"
        message = body.get("message", "replica changes are unsupported") if isinstance(body, dict) else str(body)
        return error_result(code, message)
    return error_result("UNSUPPORTED", "unsupported operation: " + operation)


def worker_info():
    return {
        "version": "reference-smoke",
        "hostname": platform.node(),
        "os": "windows",
        "arch": platform.machine(),
    }


def enroll():
    body = {
        "enrollment_token": TOKEN,
        "name": NAME,
        "capabilities": ["kudu"],
        **worker_info(),
    }
    _, response = orbit("POST", "/api/worker/enroll", body)
    return response["worker_token"]


def main():
    if not BASE or not TOKEN:
        raise RuntimeError("ORBIT_WORKER_SERVER and ORBIT_WORKER_ENROLLMENT_TOKEN are required")
    worker_token = enroll()
    if STATE:
        Path = __import__("pathlib").Path
        Path(STATE).write_text(json.dumps({"worker_token": worker_token}), encoding="utf-8")
    stopped = threading.Event()

    def heartbeat_loop():
        while not stopped.is_set():
            try:
                orbit("POST", "/api/worker/heartbeat", worker_info(), worker_token)
            except Exception as error:
                print("heartbeat failed:", error, file=sys.stderr, flush=True)
            stopped.wait(15)

    heartbeat = threading.Thread(target=heartbeat_loop, name="reference-worker-heartbeat", daemon=True)
    heartbeat.start()
    print("reference worker ready", flush=True)
    try:
        while True:
            status, job = orbit("GET", "/api/worker/jobs/next", worker_token=worker_token)
            if status == 204:
                time.sleep(0.4)
                continue
            try:
                result = execute(worker_token, job)
            except Exception as error:
                result = error_result("INTERNAL", str(error))
            result["dispatch_token"] = job["dispatch_token"]
            orbit("POST", f"/api/worker/jobs/{job['id']}/result", result, worker_token)
    finally:
        stopped.set()
        heartbeat.join(timeout=2)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        pass
