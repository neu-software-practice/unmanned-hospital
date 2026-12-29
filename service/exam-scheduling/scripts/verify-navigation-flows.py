"""Local smoke check through the gateway; creates and removes its own test patient/tasks.
Requires the local Docker stack. Does not reset existing patients or background queues.
"""
import json
import secrets
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

BASE = "http://localhost:8080"
MYSQL = "unmanned-hospital-mysql-1"

def docker(args, data=None):
    result = subprocess.run(["docker", *args], input=data, capture_output=True, encoding="utf-8")
    if result.returncode:
        raise RuntimeError("Docker verification command failed: " + result.stderr)
    return result.stdout

env = json.loads(docker(["inspect", MYSQL]))[0]["Config"]["Env"]
root_password = next(value.split("=", 1)[1] for value in env if value.startswith("MYSQL_ROOT_PASSWORD="))

def sql(statement):
    return docker(["exec", "-i", "-e", "MYSQL_PWD=" + root_password, MYSQL, "mysql", "-uroot", "--batch", "--skip-column-names", "hospital_triage"], statement)

def call(path, body=None, token=None, expected=200):
    headers = {"Content-Type": "application/json", "X-Request-ID": "navcheck-" + uuid.uuid4().hex}
    if token:
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(BASE + path, data=None if body is None else json.dumps(body).encode(), headers=headers)
    try:
        response = urllib.request.urlopen(request, timeout=35)
    except urllib.error.HTTPError as error:
        response = error
    assert response.code == expected, (path, response.code, expected)
    payload = json.load(response)
    if expected == 200:
        assert payload["code"] == 0, (path, payload.get("msg"))
    return payload.get("data")

patient = None
username = "navcheck_" + uuid.uuid4().hex[:16]
try:
    auth = call("/v1/auth/patient/register", {"username": username, "password": secrets.token_urlsafe(24)})
    patient, token = auth["patient_id"], auth["patient_token"]
    assert patient.replace("_", "").replace("-", "").isalnum()
    prefix = "/v1/ai-triage"
    directory = call(prefix + "/navigation/locations", token=token)
    version = directory["navigation_cost_version"]
    assert len(directory["locations"]) == 121
    for mode in ("auto", "stairs", "elevator"):
        query = urllib.parse.urlencode({"from": "lobby", "to": "ct", "travel_mode": mode, "navigation_cost_version": version})
        route = call(prefix + "/navigation/path?" + query, token=token)
        assert route["points"] and route["navigation_cost_version"] == version
        assert route["estimated_time_s"] > 0
    call(prefix + "/navigation/path?from=lobby&to=ct&navigation_cost_version=obsolete-check-version", token=token, expected=409)
    print("PASS ordinary navigation: directory, 3 travel modes, stale version rejection")
    stamp = int(time.time() * 1000)
    values = []
    for item in ("ITEM_BLOOD", "ITEM_CT", "ITEM_US"):
        task = "NAVCHECK_" + uuid.uuid4().hex
        values.append(f"('{task}','{patient}','demo','{patient}','{task}','{item}','PENDING',{stamp},{stamp})")
    sql("INSERT INTO hospital_triage.ai_triage_exam_tasks(task_id,patient_id,source_system,source_patient_id,source_order_item_id,exam_item_id,status,ordered_at_ms,synced_at_ms) VALUES " + ",".join(values) + ";")
    view = call(prefix + "/journey/view", token=token)
    assert view["status"] == "EMPTY" and len(view["tasks"]) == 3
    assert {task["exam_name"] for task in view["tasks"]} == {"血液检验", "CT检查", "超声检查"}
    call(prefix + "/journey/start", {"current_location": "lobby"}, token)
    completed = set()
    for _ in range(3):
        view = call(prefix + "/journey/view", token=token)
        assert view["status"] == "ACTIVE"
        task, plan = view["current_task"], view["plan"]
        assert task["task_id"] not in completed
        query = urllib.parse.urlencode({"from": view["current_location"], "to": task["room_id"], "navigation_cost_version": plan["navigation_cost_version"]})
        route = call(prefix + "/navigation/path?" + query, token=token)
        assert route["points"] and route["navigation_cost_version"] == plan["navigation_cost_version"]
        if task["exam_item_id"] == "ITEM_BLOOD":
            assert task["exam_name"] == "血液检验" and task["room_name"] == "采血处"
        step = {"plan_id": plan["plan_id"], "revision": plan["revision"], "task_id": task["task_id"]}
        call(prefix + "/journey/arrivals", step, token)
        arrived = call(prefix + "/journey/view", token=token)
        assert arrived["current_task"]["arrived_at_ms"] is not None
        assert arrived["queue"]["my_position"] is not None
        call(prefix + "/journey/completions", step, token)
        completed.add(task["task_id"])
    view = call(prefix + "/journey/view", token=token)
    assert view["status"] == "COMPLETED" and len(completed) == 3
    call(prefix + "/journey/restart", {}, token)
    view = call(prefix + "/journey/view", token=token)
    assert view["status"] == "EMPTY" and all(task["status"] == "PENDING" for task in view["tasks"])
    print("PASS examination navigation: schedule, route, arrival, queue, completion, replan, finish, restart")
finally:
    if patient:
        sql(f"""START TRANSACTION;
DELETE q FROM hospital_triage.ai_triage_exam_queue_entries q JOIN hospital_triage.ai_triage_exam_tasks t ON t.task_id=q.task_id WHERE t.patient_id='{patient}';
DELETE i FROM hospital_triage.ai_triage_exam_plan_items i JOIN hospital_triage.ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision WHERE p.patient_id='{patient}';
DELETE FROM hospital_triage.ai_triage_exam_plans WHERE patient_id='{patient}';
DELETE FROM hospital_triage.ai_triage_exam_tasks WHERE patient_id='{patient}';
DELETE FROM hospital_record.patient_profiles WHERE patient_id='{patient}' AND username='{username}';
COMMIT;""")
        print("CLEANUP complete: temporary verification patient and tasks removed")
