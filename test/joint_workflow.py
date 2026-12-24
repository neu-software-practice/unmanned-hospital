#!/usr/bin/env python3
"""Local joint-workflow acceptance for the gateway-backed outpatient demo.

Required environment variables:
  GATEWAY_PORT  Port of the local gateway on 127.0.0.1.
  LAB_TOKEN     Bearer token for the local laboratory station.

The script creates a fresh patient on every run. It does not load a .env file
or print credentials. Optional DOCTOR_USERNAME/DOCTOR_PASSWORD override the
documented local demo doctor accounts. Optional EXAM_REFUND_TEST=1 and
EXAM_AUTO_TEST=1 add isolated exam billing checks.
"""

from __future__ import annotations

import email.utils
import json
import os
import secrets
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from typing import Any, Dict, List, Optional, Sequence, Tuple


API_PREFIX = "/v1/ai-triage"
QUEUE_STATUSES = {"WAITING", "CALLED", "SKIPPED", "IN_PROGRESS", "COMPLETED"}
EXAM_STATUSES = {"UNPAID", "PAID", "ACCEPTED", "PERFORMED", "PUBLISHED", "REVIEWED", "CANCELLED"}
ACTIVE_DOCTOR_QUEUE_STATUSES = {"WAITING", "CALLED", "IN_PROGRESS"}
DEMO_DOCTORS = (
    ("doc_zhang", "123456"),
    ("doc_li", "123456"),
    ("doc_zhao", "123456"),
    ("doc_wang", "123456"),
)


class CheckFailure(RuntimeError):
    pass


def require(condition: bool, message: str) -> None:
    if not condition:
        raise CheckFailure(message)


def progress(message: str) -> None:
    print(f"[joint-workflow] {message}", flush=True)


def request_id(prefix: str) -> str:
    value = f"{prefix}-{uuid.uuid4().hex}"
    require(len(value) <= 128, "生成的 X-Request-ID 超过 128 个字符")
    return value


def shanghai_today() -> str:
    return datetime.now(timezone(timedelta(hours=8))).date().isoformat()


def is_int(value: Any) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def object_value(value: Any, label: str) -> Dict[str, Any]:
    require(isinstance(value, dict), f"{label} 应为 JSON 对象")
    return value


def list_value(value: Any, label: str) -> List[Any]:
    require(isinstance(value, list), f"{label} 应为 JSON 数组")
    return value


def string_value(value: Any, label: str, *, allow_empty: bool = False) -> str:
    require(isinstance(value, str), f"{label} 应为字符串")
    if not allow_empty:
        require(bool(value.strip()), f"{label} 不能为空")
    return value


def nullable_string(value: Any, label: str) -> Optional[str]:
    if value is None:
        return None
    return string_value(value, label)


def int_value(value: Any, label: str, *, minimum: int = 0, nullable: bool = False) -> Optional[int]:
    if nullable and value is None:
        return None
    require(is_int(value), f"{label} 应为整数")
    require(value >= minimum, f"{label} 应不小于 {minimum}")
    return value


def number_value(value: Any, label: str, *, minimum: float = 0.0) -> float:
    require(isinstance(value, (int, float)) and not isinstance(value, bool), f"{label} 应为数值")
    require(value >= minimum, f"{label} 应不小于 {minimum}")
    return float(value)


@dataclass
class RawResponse:
    status: int
    payload: Optional[Dict[str, Any]]
    headers: Dict[str, str]

    @property
    def succeeded(self) -> bool:
        return (
            200 <= self.status < 300
            and isinstance(self.payload, dict)
            and self.payload.get("code") == 0
        )


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[no-untyped-def]
        return None


class GatewayClient:
    def __init__(self, port: int) -> None:
        self.base = f"http://127.0.0.1:{port}"
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            _NoRedirect(),
        )

    def raw(
        self,
        method: str,
        path: str,
        *,
        token: Optional[str] = None,
        body: Optional[Dict[str, Any]] = None,
        headers: Optional[Dict[str, str]] = None,
    ) -> RawResponse:
        require(path.startswith("/"), f"非法接口路径：{path}")
        encoded_body = None
        request_headers = {"Accept": "application/json"}
        if token is not None:
            request_headers["Authorization"] = f"Bearer {token}"
        if headers:
            request_headers.update(headers)
        if body is not None:
            encoded_body = json.dumps(body, ensure_ascii=False).encode("utf-8")
            request_headers["Content-Type"] = "application/json"
        elif method in {"POST", "PUT", "PATCH"}:
            request_headers["Content-Type"] = "application/json"

        url = self.base + path
        for attempt in range(7):
            request = urllib.request.Request(
                url,
                data=encoded_body,
                headers=request_headers,
                method=method,
            )
            try:
                with self.opener.open(request, timeout=30) as response:
                    status = response.getcode()
                    raw_headers = {key.lower(): value for key, value in response.headers.items()}
                    raw_body = response.read()
            except urllib.error.HTTPError as error:
                status = error.code
                raw_headers = {key.lower(): value for key, value in error.headers.items()}
                raw_body = error.read()
            except (urllib.error.URLError, OSError) as error:
                raise CheckFailure(f"本机网关请求失败：{method} {path} ({error.reason if hasattr(error, 'reason') else error})") from None

            payload = self._decode(raw_body)
            if status == 429:
                if attempt == 6:
                    raise CheckFailure(f"本机网关持续限流：{method} {path}，重试 6 次后仍为 HTTP 429")
                delay = self._retry_delay(raw_headers, attempt)
                progress(f"网关限流，等待 {delay:.1f} 秒后重试 {method} {path}")
                time.sleep(delay)
                continue
            return RawResponse(status=status, payload=payload, headers=raw_headers)
        raise CheckFailure(f"本机网关请求未完成：{method} {path}")

    @staticmethod
    def _decode(raw_body: bytes) -> Optional[Dict[str, Any]]:
        if not raw_body:
            return None
        try:
            value = json.loads(raw_body.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError):
            return None
        return value if isinstance(value, dict) else None

    @staticmethod
    def _retry_delay(headers: Dict[str, str], attempt: int) -> float:
        supplied = headers.get("retry-after")
        if supplied:
            try:
                seconds = float(supplied)
                if seconds >= 0:
                    return min(seconds, 60.0)
            except ValueError:
                try:
                    when = email.utils.parsedate_to_datetime(supplied)
                    if when.tzinfo is None:
                        when = when.replace(tzinfo=timezone.utc)
                    seconds = (when - datetime.now(timezone.utc)).total_seconds()
                    return min(max(seconds, 0.0), 60.0)
                except (TypeError, ValueError, OverflowError):
                    pass
        return min(0.5 * (2 ** attempt), 8.0)

    def data(self, response: RawResponse, label: str) -> Any:
        if response.succeeded:
            require("data" in response.payload, f"{label} 响应缺少 data")
            return response.payload["data"]
        self.fail_response(response, label)

    @staticmethod
    def fail_response(response: RawResponse, label: str) -> None:
        code = response.payload.get("code") if isinstance(response.payload, dict) else None
        message = response.payload.get("msg") if isinstance(response.payload, dict) else None
        detail = f"HTTP {response.status}"
        if code is not None:
            detail += f", code={code}"
        if isinstance(message, str) and message.strip():
            detail += f", msg={message.strip()[:240]}"
        raise CheckFailure(f"{label}失败：{detail}")


def validate_queue(value: Any, label: str, appointment_id: Optional[str] = None) -> Dict[str, Any]:
    queue = object_value(value, label)
    required = {
        "appointment_id",
        "queue_no",
        "current_no",
        "ahead_count",
        "estimated_minutes",
        "queue_status",
        "called_at_ms",
        "location_id",
        "location_name",
    }
    missing = sorted(required - set(queue))
    require(not missing, f"{label} 缺少字段：{', '.join(missing)}")
    actual_id = string_value(queue["appointment_id"], f"{label}.appointment_id")
    if appointment_id is not None:
        require(actual_id == appointment_id, f"{label}.appointment_id 应为 {appointment_id}")
    string_value(queue["queue_no"], f"{label}.queue_no")
    nullable_string(queue["current_no"], f"{label}.current_no")
    int_value(queue["ahead_count"], f"{label}.ahead_count")
    int_value(queue["estimated_minutes"], f"{label}.estimated_minutes")
    status = string_value(queue["queue_status"], f"{label}.queue_status")
    require(status in QUEUE_STATUSES, f"{label}.queue_status 值非法：{status}")
    called_at = int_value(queue["called_at_ms"], f"{label}.called_at_ms", nullable=True)
    nullable_string(queue["location_id"], f"{label}.location_id")
    nullable_string(queue["location_name"], f"{label}.location_name")
    if status == "CALLED":
        require(called_at is not None, f"{label} 为 CALLED 时 called_at_ms 不能为空")
        require(
            queue["current_no"] == queue["queue_no"],
            f"{label} 为 CALLED 时 current_no 应等于本人 queue_no",
        )
    return queue


def doctor_call_queue(client: GatewayClient, token: str) -> List[Dict[str, Any]]:
    response = client.raw("GET", f"{API_PREFIX}/doctor/call-queue", token=token)
    data = object_value(client.data(response, "查询医生叫号队列"), "医生叫号队列 data")
    items = list_value(data.get("items"), "医生叫号队列 items")
    return [validate_queue(item, f"医生叫号队列 items[{index}]") for index, item in enumerate(items)]


def patient_queue(client: GatewayClient, token: str, appointment_id: str) -> Dict[str, Any]:
    path = f"{API_PREFIX}/appointments/{urllib.parse.quote(appointment_id, safe='')}/queue"
    response = client.raw("GET", path, token=token)
    return validate_queue(client.data(response, "查询患者叫号队列"), "患者叫号队列", appointment_id)


def assert_called_once(items: Sequence[Dict[str, Any]], appointment_id: str) -> Dict[str, Any]:
    called = [item for item in items if item["queue_status"] == "CALLED"]
    require(len(called) <= 1, "同一医生同时出现多个 CALLED 患者")
    require(len(called) == 1, "叫号后医生队列中没有唯一 CALLED 患者")
    require(called[0]["appointment_id"] == appointment_id, "CALLED 患者不是本次验收患者")
    return called[0]


def doctor_candidates() -> List[Tuple[str, str]]:
    username = os.environ.get("DOCTOR_USERNAME")
    password = os.environ.get("DOCTOR_PASSWORD")
    if username is not None or password is not None:
        require(bool(username and password), "DOCTOR_USERNAME 与 DOCTOR_PASSWORD 必须同时设置")
        return [(username or "", password or "")]
    return list(DEMO_DOCTORS)


def login_and_select_doctor(
    client: GatewayClient,
    today: str,
    patient_token: str,
) -> Tuple[str, str, str, Dict[str, Any]]:
    had_available_slot = False
    had_busy_doctor = False
    authentication_failures = 0

    for username, password in doctor_candidates():
        login = client.raw(
            "POST",
            "/v1/auth/doctor/login",
            body={"username": username, "password": password},
        )
        if not login.succeeded:
            code = login.payload.get("code") if isinstance(login.payload, dict) else None
            if login.status == 401 or code == 40101:
                authentication_failures += 1
                continue
            client.fail_response(login, f"医生 {username} 登录")

        login_data = object_value(client.data(login, "医生登录"), "医生登录 data")
        doctor_token = string_value(login_data.get("doctor_token"), "doctor_token")
        doctor = object_value(login_data.get("doctor"), "医生登录 doctor")
        doctor_id = string_value(doctor.get("doctor_id"), "doctor_id")

        queue_items = doctor_call_queue(client, doctor_token)
        active = [item for item in queue_items if item["queue_status"] in ACTIVE_DOCTOR_QUEUE_STATUSES]

        query = urllib.parse.urlencode({"doctor_id": doctor_id, "date": today})
        slots_response = client.raw("GET", f"{API_PREFIX}/slots?{query}", token=patient_token)
        slots_data = object_value(client.data(slots_response, "查询当天号源"), "当天号源 data")
        raw_slots = list_value(slots_data.get("slots"), "当天号源 slots")
        slots: List[Dict[str, Any]] = []
        for index, raw_slot in enumerate(raw_slots):
            slot = object_value(raw_slot, f"号源 slots[{index}]")
            string_value(slot.get("slot_id"), f"号源 slots[{index}].slot_id")
            string_value(slot.get("date"), f"号源 slots[{index}].date")
            remaining = int_value(slot.get("remaining"), f"号源 slots[{index}].remaining")
            require(remaining is not None, f"号源 slots[{index}].remaining 不能为空")
            if slot["date"] == today and remaining > 0:
                slots.append(slot)

        if slots:
            had_available_slot = True
            if not active:
                slots.sort(key=lambda item: (str(item.get("time_slot", "")), item["slot_id"]))
                return doctor_token, doctor_id, username, slots[0]
            had_busy_doctor = True

    if had_busy_doctor and had_available_slot:
        raise CheckFailure(
            "当天有可用号源，但候选医生均存在未结束的叫号队列；为避免影响其他患者，本次验收停止"
        )
    if had_available_slot:
        raise CheckFailure("名额不足：没有找到当天仍有余号的医生")
    if authentication_failures == len(doctor_candidates()):
        raise CheckFailure("没有可用医生账号；请提供正确的 DOCTOR_USERNAME 和 DOCTOR_PASSWORD")
    raise CheckFailure("名额不足：候选医生当天均没有可预约号源")


def register_patient(client: GatewayClient) -> Tuple[str, str]:
    suffix = secrets.token_hex(6)
    username = f"it_{int(time.time() * 1000)}_{suffix}"
    password = secrets.token_urlsafe(24)
    response = client.raw(
        "POST",
        "/v1/auth/patient/register",
        body={"username": username, "password": password},
    )
    data = object_value(client.data(response, "注册一次性演示患者"), "患者注册 data")
    patient_id = string_value(data.get("patient_id"), "patient_id")
    token = string_value(data.get("patient_token"), "patient_token")
    return patient_id, token


def book_today_appointment(
    client: GatewayClient,
    patient_token: str,
    slots: Sequence[Dict[str, Any]],
) -> Dict[str, Any]:
    last_full_message = ""
    for slot in slots:
        response = client.raw(
            "POST",
            f"{API_PREFIX}/appointments",
            token=patient_token,
            headers={"X-Request-ID": request_id("book")},
            body={"slot_id": slot["slot_id"]},
        )
        if response.succeeded:
            data = object_value(client.data(response, "预约当天号源"), "预约 data")
            appointment_id = string_value(data.get("appointment_id"), "appointment_id")
            require(data.get("slot_id") == slot["slot_id"], "预约返回的 slot_id 与请求不一致")
            require(string_value(data.get("status"), "预约 status") == "BOOKED", "新预约状态应为 BOOKED")
            data["appointment_id"] = appointment_id
            return data
        if response.status == 409:
            last_full_message = "号源已被其他预约占用"
            continue
        client.fail_response(response, "预约当天号源")
    detail = f"（{last_full_message}）" if last_full_message else ""
    raise CheckFailure(f"名额不足：所选当天可用号源均无法预约{detail}")


def validate_navigation_path(value: Any, label: str) -> Dict[str, Any]:
    route = object_value(value, label)
    points = list_value(route.get("points"), f"{label}.points")
    list_value(route.get("steps"), f"{label}.steps")
    require(bool(points), f"{label}.points 不能为空")
    number_value(route.get("estimated_time_s"), f"{label}.estimated_time_s")
    return route


def path_request(
    client: GatewayClient,
    token: str,
    start_id: str,
    target_id: str,
    version: Optional[str],
) -> RawResponse:
    parameters: Dict[str, str] = {"from": start_id, "to": target_id}
    if version is not None:
        parameters["navigation_cost_version"] = version
    query = urllib.parse.urlencode(parameters)
    return client.raw("GET", f"{API_PREFIX}/navigation/path?{query}", token=token)


def choose_start_location(
    client: GatewayClient,
    patient_token: str,
    target_id: str,
) -> Tuple[str, Optional[str]]:
    response = client.raw("GET", f"{API_PREFIX}/navigation/locations", token=patient_token)
    data = object_value(client.data(response, "查询导航地点"), "导航地点 data")
    raw_locations = list_value(data.get("locations"), "导航地点 locations")
    locations = [object_value(item, f"导航地点 locations[{index}]") for index, item in enumerate(raw_locations)]
    ids = [string_value(item.get("id"), "导航地点 id") for item in locations]
    require(target_id in ids, f"导航地点目录缺少检查目标 {target_id}")
    version = data.get("navigation_cost_version")
    if version is not None:
        version = string_value(version, "navigation_cost_version")

    candidates = [location_id for location_id in ids if location_id != target_id]
    candidates.sort(key=lambda location_id: 0 if location_id == "lobby" else 1)
    require(bool(candidates), "导航地点目录中只有一个地点，无法选择检查起点")

    for candidate in candidates:
        route_response = path_request(client, patient_token, candidate, target_id, version)
        if route_response.succeeded:
            validate_navigation_path(
                client.data(route_response, f"规划 {candidate} 到 {target_id} 路径"),
                f"{candidate} 到 {target_id} 路径",
            )
            return candidate, version
        if route_response.status not in {400, 404, 409}:
            client.fail_response(route_response, f"规划 {candidate} 到 {target_id} 路径")
    raise CheckFailure(f"导航路网不可达：没有任何地点可以到达检查目标 {target_id}")


def wait_for_formal_task(
    client: GatewayClient,
    patient_token: str,
    exam_id: str,
    timeout_seconds: float = 45.0,
) -> Dict[str, Any]:
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到 Journey"
    announced = False
    while time.monotonic() < deadline:
        response = client.raw("GET", f"{API_PREFIX}/journey", token=patient_token)
        journey = object_value(client.data(response, "轮询检查任务同步"), "Journey data")
        tasks = list_value(journey.get("tasks"), "Journey tasks")
        last_state = f"status={journey.get('status')}, tasks={len(tasks)}"
        for raw_task in tasks:
            task = object_value(raw_task, "Journey task")
            if task.get("task_id") == exam_id:
                status = string_value(task.get("status"), "Journey task.status")
                require(status == "PENDING", f"新同步的正式检查任务状态应为 PENDING，实际为 {status}")
                return task
        if not announced:
            progress("等待缴费后的正式检查任务同步")
            announced = True
        time.sleep(0.5)
    raise CheckFailure(f"等待正式检查任务 {exam_id} 同步超时：{last_state}")


def validate_exam(value: Any, label: str) -> Dict[str, Any]:
    exam = object_value(value, label)
    required = {
        "exam_id",
        "encounter_id",
        "appointment_id",
        "patient_id",
        "doctor_id",
        "code",
        "status",
        "called_at_ms",
        "performed_at_ms",
    }
    missing = sorted(required - set(exam))
    require(not missing, f"{label} 缺少字段：{', '.join(missing)}")
    exam_id = string_value(exam["exam_id"], f"{label}.exam_id")
    require(exam_id.startswith("EXAM_"), f"{label}.exam_id 应以 EXAM_ 开头")
    status = string_value(exam["status"], f"{label}.status")
    require(status in EXAM_STATUSES, f"{label}.status 值非法：{status}")
    int_value(exam["called_at_ms"], f"{label}.called_at_ms", nullable=True)
    int_value(exam["performed_at_ms"], f"{label}.performed_at_ms", nullable=True)
    for field in ("order_no", "billing_status"):
        if field in exam and exam[field] is not None:
            string_value(exam[field], f"{label}.{field}", allow_empty=True)
    if "name" in exam:
        string_value(exam["name"], f"{label}.name")
    if "price_cents" in exam:
        int_value(exam["price_cents"], f"{label}.price_cents", minimum=1)
    return exam


def optional_text(value: Any, label: str) -> Optional[str]:
    if value is None:
        return None
    text = string_value(value, label, allow_empty=True)
    return text.strip() or None


def catalog_entry(items: Sequence[Any], code: str) -> Dict[str, Any]:
    for index, raw_item in enumerate(items):
        item = object_value(raw_item, f"检查目录 items[{index}]")
        if item.get("code") == code:
            string_value(item.get("name"), f"检查目录 {code}.name")
            int_value(item.get("price_cents"), f"检查目录 {code}.price_cents", minimum=1)
            return item
    raise CheckFailure(f"检查目录缺少项目 {code}")


def extra_catalog_entry(items: Sequence[Any], main_code: str) -> Dict[str, Any]:
    candidates: List[Dict[str, Any]] = []
    for index, raw_item in enumerate(items):
        item = object_value(raw_item, f"检查目录 items[{index}]")
        code = string_value(item.get("code"), f"检查目录 items[{index}].code")
        if code == main_code:
            continue
        string_value(item.get("name"), f"检查目录 {code}.name")
        int_value(item.get("price_cents"), f"检查目录 {code}.price_cents", minimum=1)
        candidates.append(item)
    require(bool(candidates), "检查目录没有可用于退款验收的第二项检查")
    candidates.sort(key=lambda item: (item["price_cents"], item["code"]))
    return candidates[0]


def create_exam_order(
    client: GatewayClient,
    doctor_token: str,
    encounter_id: str,
    appointment_id: str,
    patient_id: str,
    doctor_id: str,
    code: str,
) -> Dict[str, Any]:
    response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/encounters/{urllib.parse.quote(encounter_id, safe='')}/exams",
        token=doctor_token,
        headers={"X-Request-ID": request_id("order-exam")},
        body={"code": code, "note": f"联合验收 {uuid.uuid4().hex[:8]}"},
    )
    exam = validate_exam(client.data(response, f"开检查 {code}"), f"开检查 {code} 返回 Exam")
    require(exam["status"] == "UNPAID", f"新开检查 {code} 状态应为 UNPAID")
    require(exam["encounter_id"] == encounter_id, f"检查单 {code} encounter_id 不一致")
    require(exam["appointment_id"] == appointment_id, f"检查单 {code} appointment_id 不一致")
    require(exam["patient_id"] == patient_id, f"检查单 {code} patient_id 不一致")
    require(exam["doctor_id"] == doctor_id, f"检查单 {code} doctor_id 不一致")
    require(exam["code"] == code, f"检查单 {code} code 不一致")
    return exam


def patient_exam_detail(client: GatewayClient, patient_token: str, exam_id: str, label: str) -> Dict[str, Any]:
    response = client.raw(
        "GET",
        f"{API_PREFIX}/exam-orders/{urllib.parse.quote(exam_id, safe='')}",
        token=patient_token,
    )
    return validate_exam(client.data(response, label), label)


def wait_for_exam_binding(
    client: GatewayClient,
    patient_token: str,
    exam_id: str,
    timeout_seconds: float = 45.0,
) -> Dict[str, Any]:
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到检查单"
    announced = False
    while time.monotonic() < deadline:
        exam = patient_exam_detail(client, patient_token, exam_id, "轮询检查单统一订单绑定")
        order_no = optional_text(exam.get("order_no"), "Exam.order_no")
        billing_status = optional_text(exam.get("billing_status"), "Exam.billing_status")
        last_state = f"order_no={'已绑定' if order_no else '未绑定'}, billing_status={billing_status or '空'}"
        if order_no:
            return exam
        if not announced:
            progress("等待检查单异步绑定计费订单")
            announced = True
        time.sleep(0.75)
    raise CheckFailure(f"等待检查单 {exam_id} 绑定计费订单超时：{last_state}")


def wait_for_exam_status(
    client: GatewayClient,
    patient_token: str,
    exam_id: str,
    expected: str,
    timeout_seconds: float = 30.0,
) -> Dict[str, Any]:
    require(expected in EXAM_STATUSES, f"非法检查目标状态：{expected}")
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到检查单"
    while time.monotonic() < deadline:
        exam = patient_exam_detail(client, patient_token, exam_id, f"轮询检查状态 {expected}")
        status = exam["status"]
        last_state = status
        if status == expected:
            return exam
        if expected != "CANCELLED" and status == "CANCELLED":
            raise CheckFailure(f"检查单 {exam_id} 在等待 {expected} 时已被撤销")
        time.sleep(0.75)
    raise CheckFailure(f"等待检查单 {exam_id} 状态 {expected} 超时：{last_state}")


def billing_account(
    client: GatewayClient,
    patient_token: str,
    label: str,
) -> Tuple[int, List[Dict[str, Any]]]:
    response = client.raw("GET", "/v1/billing/account?ledger_limit=50", token=patient_token)
    data = object_value(client.data(response, label), f"{label} data")
    balance = int_value(data.get("balance_cents"), f"{label}.balance_cents")
    require(balance is not None, f"{label}.balance_cents 不能为空")
    raw_ledgers = data.get("recent_ledgers")
    if raw_ledgers is None:
        ledgers: List[Dict[str, Any]] = []
    else:
        ledgers = [
            object_value(item, f"{label}.recent_ledgers[{index}]")
            for index, item in enumerate(list_value(raw_ledgers, f"{label}.recent_ledgers"))
        ]
    return balance, ledgers


def recharge_account(client: GatewayClient, patient_token: str, amount_cents: int) -> int:
    recharge_id = request_id("recharge")
    response = client.raw(
        "POST",
        "/v1/billing/account/recharge",
        token=patient_token,
        headers={"X-Request-ID": recharge_id},
        body={
            "request_id": recharge_id,
            "amount_cents": amount_cents,
            "channel": "mockpay",
        },
    )
    data = object_value(client.data(response, "充值预存余额"), "充值余额 data")
    balance = int_value(data.get("balance_cents"), "充值余额 balance_cents")
    require(balance is not None, "充值余额 balance_cents 不能为空")
    return balance


def account_balance_and_auto_deduct(
    client: GatewayClient,
    patient_token: str,
    label: str,
) -> Tuple[int, bool]:
    response = client.raw("GET", "/v1/billing/account?ledger_limit=0", token=patient_token)
    data = object_value(client.data(response, label), f"{label} data")
    balance = int_value(data.get("balance_cents"), f"{label}.balance_cents")
    auto_deduct = data.get("auto_deduct")
    require(balance is not None, f"{label}.balance_cents 不能为空")
    require(isinstance(auto_deduct, bool), f"{label}.auto_deduct 应为布尔值")
    return balance, auto_deduct


def set_auto_deduct(client: GatewayClient, patient_token: str, enabled: bool) -> None:
    response = client.raw(
        "PUT",
        "/v1/billing/account/settings",
        token=patient_token,
        body={"auto_deduct": enabled},
    )
    data = object_value(client.data(response, "设置自动扣款"), "设置自动扣款 data")
    actual = data.get("auto_deduct")
    require(isinstance(actual, bool) and actual == enabled, "自动扣款设置未生效")


def withdraw_account(client: GatewayClient, patient_token: str, amount_cents: int) -> int:
    withdraw_id = request_id("withdraw")
    response = client.raw(
        "POST",
        "/v1/billing/account/withdraw",
        token=patient_token,
        headers={"X-Request-ID": withdraw_id},
        body={"request_id": withdraw_id, "amount_cents": amount_cents},
    )
    data = object_value(client.data(response, "提现余额"), "提现余额 data")
    balance = int_value(data.get("balance_cents"), "提现余额 balance_cents")
    require(balance is not None, "提现余额 balance_cents 不能为空")
    return balance


def validate_billing_exam_order(
    value: Any,
    exam: Dict[str, Any],
    label: str,
    expected_order_no: Optional[str] = None,
) -> Dict[str, Any]:
    order = object_value(value, label)
    order_no = string_value(order.get("order_no"), f"{label}.order_no")
    if expected_order_no is not None:
        require(order_no == expected_order_no, f"{label}.order_no 应为 {expected_order_no}")
    require(order.get("order_type") == "EXAMINATION", f"{label}.order_type 应为 EXAMINATION")
    require(order.get("source") == "OUTPATIENT", f"{label}.source 应为 OUTPATIENT")
    session_id = string_value(order.get("session_id"), f"{label}.session_id")
    require(session_id.startswith("ENC_"), f"{label}.session_id 应以 ENC_ 开头")
    require(session_id == exam["encounter_id"], f"{label}.session_id 与检查就诊不一致")
    prescription_id = order.get("prescription_id")
    if prescription_id is not None:
        require(
            not string_value(prescription_id, f"{label}.prescription_id", allow_empty=True).strip(),
            f"{label}.prescription_id 应为空",
        )
    items = order.get("items")
    if items is not None:
        require(isinstance(items, list) and not items, f"{label}.items 应为空数组")
    pickup_code = order.get("pickup_code")
    if pickup_code is not None:
        require(
            not string_value(pickup_code, f"{label}.pickup_code", allow_empty=True).strip(),
            f"{label} 不应生成取药码",
        )
    require(order.get("exam_id") == exam["exam_id"], f"{label}.exam_id 与检查单不一致")
    exam_name = string_value(order.get("exam_name"), f"{label}.exam_name")
    if exam.get("name") is not None:
        require(exam_name == exam["name"], f"{label}.exam_name 与检查项目名称不一致")
    status = string_value(order.get("status"), f"{label}.status")
    total = int_value(order.get("total_amount_cents"), f"{label}.total_amount_cents", minimum=1)
    require(total is not None, f"{label}.total_amount_cents 不能为空")
    if exam.get("price_cents") is not None:
        require(total == exam["price_cents"], f"{label}.total_amount_cents 与检查目录金额不一致")
    balance_paid = int_value(order.get("balance_paid_cents"), f"{label}.balance_paid_cents", nullable=True)
    channel_paid = int_value(order.get("channel_paid_cents"), f"{label}.channel_paid_cents", nullable=True)
    if balance_paid is not None and channel_paid is not None:
        require(balance_paid + channel_paid <= total, f"{label} 支付拆分超过订单总额")
        if status in {"PAID", "REFUNDING", "REFUNDED"}:
            require(balance_paid + channel_paid == total, f"{label} 已支付订单拆分应等于订单总额")
    if status in {"PAID", "REFUNDING", "REFUNDED"}:
        require(
            int_value(order.get("paid_at_ms"), f"{label}.paid_at_ms", nullable=True) is not None,
            f"{label}.paid_at_ms 不能为空",
        )
    if order.get("current_balance_cents") is not None:
        int_value(order.get("current_balance_cents"), f"{label}.current_balance_cents")
    return order


def billing_exam_order(
    client: GatewayClient,
    patient_token: str,
    exam: Dict[str, Any],
    order_no: str,
    label: str,
) -> Dict[str, Any]:
    response = client.raw(
        "GET",
        f"/v1/billing/orders/{urllib.parse.quote(order_no, safe='')}",
        token=patient_token,
    )
    return validate_billing_exam_order(
        client.data(response, label),
        exam,
        label,
        expected_order_no=order_no,
    )


def wait_for_session_exam_orders(
    client: GatewayClient,
    patient_token: str,
    session_id: str,
    exams: Sequence[Dict[str, Any]],
    timeout_seconds: float = 30.0,
) -> List[Dict[str, Any]]:
    expected: Dict[str, Dict[str, Any]] = {}
    for exam in exams:
        order_no = optional_text(exam.get("order_no"), "Exam.order_no")
        require(order_no is not None, f"检查单 {exam['exam_id']} 尚未绑定 order_no")
        expected[order_no] = exam

    deadline = time.monotonic() + timeout_seconds
    last_count = 0
    while time.monotonic() < deadline:
        query = urllib.parse.urlencode({"session_id": session_id, "limit": 100, "offset": 0})
        response = client.raw("GET", f"/v1/billing/orders?{query}", token=patient_token)
        data = object_value(client.data(response, "查询本次就诊统一订单"), "统一订单列表 data")
        raw_orders = list_value(data.get("orders"), "统一订单列表 orders")
        orders = [object_value(item, f"统一订单列表 orders[{index}]") for index, item in enumerate(raw_orders)]
        by_no = {order.get("order_no"): order for order in orders if isinstance(order.get("order_no"), str)}
        last_count = len(by_no)
        if all(order_no in by_no for order_no in expected):
            matched = [
                validate_billing_exam_order(
                    by_no[order_no],
                    exam,
                    f"统一订单列表 {order_no}",
                    expected_order_no=order_no,
                )
                for order_no, exam in expected.items()
            ]
            return matched
        time.sleep(0.75)
    raise CheckFailure(
        f"等待本次就诊统一订单同步超时：需要 {len(expected)} 笔，当前可见 {last_count} 笔"
    )


def wait_for_billing_order_status(
    client: GatewayClient,
    patient_token: str,
    exam: Dict[str, Any],
    order_no: str,
    expected: str,
    timeout_seconds: float = 30.0,
) -> Dict[str, Any]:
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到订单"
    while time.monotonic() < deadline:
        order = billing_exam_order(client, patient_token, exam, order_no, f"轮询统一订单 {expected}")
        last_state = order["status"]
        if order["status"] == expected:
            return order
        time.sleep(0.75)
    raise CheckFailure(f"等待统一订单 {order_no} 状态 {expected} 超时：{last_state}")


def pay_billing_exam_order(
    client: GatewayClient,
    patient_token: str,
    exam: Dict[str, Any],
    order_no: str,
    *,
    use_balance: bool,
) -> Dict[str, Any]:
    current = billing_exam_order(client, patient_token, exam, order_no, "读取待支付统一订单")
    if current["status"] == "PAID":
        return current
    if current["status"] == "PAYING":
        return wait_for_billing_order_status(client, patient_token, exam, order_no, "PAID")
    require(current["status"] == "UNPAID", f"检查统一订单当前状态不能支付：{current['status']}")
    response = client.raw(
        "POST",
        f"/v1/billing/orders/{urllib.parse.quote(order_no, safe='')}/pay",
        token=patient_token,
        headers={"X-Request-ID": request_id("pay-exam")},
        body={"channel": "mockpay", "use_balance": use_balance},
    )
    paid = validate_billing_exam_order(
        client.data(response, "统一支付检查费"),
        exam,
        "统一支付检查费返回订单",
        expected_order_no=order_no,
    )
    if paid["status"] != "PAID":
        paid = wait_for_billing_order_status(client, patient_token, exam, order_no, "PAID")
    return paid


def refund_billing_exam_order(
    client: GatewayClient,
    patient_token: str,
    exam: Dict[str, Any],
    order_no: str,
    reason: str,
) -> Dict[str, Any]:
    response = client.raw(
        "POST",
        f"/v1/billing/orders/{urllib.parse.quote(order_no, safe='')}/refund",
        token=patient_token,
        headers={"X-Request-ID": request_id("refund-exam")},
        body={"reason": reason},
    )
    refunded = validate_billing_exam_order(
        client.data(response, "统一退款检查费"),
        exam,
        "统一退款检查费返回订单",
        expected_order_no=order_no,
    )
    if refunded["status"] != "REFUNDED":
        refunded = wait_for_billing_order_status(client, patient_token, exam, order_no, "REFUNDED")
    return refunded


def cancel_exam_order_by_doctor(
    client: GatewayClient,
    doctor_token: str,
    exam_id: str,
    reason: str,
) -> Dict[str, Any]:
    response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/exam-orders/{urllib.parse.quote(exam_id, safe='')}/cancel",
        token=doctor_token,
        headers={"X-Request-ID": request_id("cancel-exam")},
        body={"reason": reason},
    )
    return validate_exam(client.data(response, "医生撤销检查"), "医生撤销检查返回 Exam")


def wait_for_journey_task_status(
    client: GatewayClient,
    patient_token: str,
    task_id: str,
    expected: str,
    timeout_seconds: float = 45.0,
) -> Dict[str, Any]:
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到 Journey"
    while time.monotonic() < deadline:
        response = client.raw("GET", f"{API_PREFIX}/journey", token=patient_token)
        journey = object_value(client.data(response, "轮询导航任务状态"), "Journey data")
        tasks = list_value(journey.get("tasks"), "Journey tasks")
        last_state = f"tasks={len(tasks)}"
        for raw_task in tasks:
            task = object_value(raw_task, "Journey task")
            if task.get("task_id") != task_id:
                continue
            status = string_value(task.get("status"), "Journey task.status")
            last_state = status
            if status == expected:
                return task
            break
        time.sleep(0.75)
    raise CheckFailure(f"等待导航任务 {task_id} 状态 {expected} 超时：{last_state}")


def lab_action(
    client: GatewayClient,
    lab_token: str,
    method: str,
    path: str,
    label: str,
    *,
    body: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    response = client.raw(
        method,
        path,
        token=lab_token,
        headers={"X-Request-ID": request_id("lab")},
        body=body,
    )
    return validate_exam(client.data(response, label), label)


def wait_for_completed_journey(
    client: GatewayClient,
    patient_token: str,
    exam_id: str,
    timeout_seconds: float = 20.0,
) -> Dict[str, Any]:
    deadline = time.monotonic() + timeout_seconds
    last_state = "未读取到 Journey"
    while time.monotonic() < deadline:
        response = client.raw("GET", f"{API_PREFIX}/journey/view", token=patient_token)
        journey = object_value(client.data(response, "查询采样后的检查流程"), "Journey view data")
        tasks = list_value(journey.get("tasks"), "Journey view tasks")
        task_status = None
        for raw_task in tasks:
            task = object_value(raw_task, "Journey view task")
            if task.get("task_id") == exam_id:
                task_status = task.get("status")
                break
        last_state = f"status={journey.get('status')}, task={task_status}"
        if journey.get("status") == "COMPLETED" and task_status == "COMPLETED":
            return journey
        time.sleep(0.5)
    raise CheckFailure(f"采样后正式检查任务未变为 COMPLETED：{last_state}")


def run() -> None:
    raw_port = os.environ.get("GATEWAY_PORT")
    raw_lab_token = os.environ.get("LAB_TOKEN")
    require(raw_port is not None and raw_port.strip(), "缺少环境变量 GATEWAY_PORT")
    require(raw_lab_token is not None and raw_lab_token.strip(), "缺少环境变量 LAB_TOKEN")
    lab_token = raw_lab_token.strip()
    try:
        port = int(raw_port)
    except ValueError:
        raise CheckFailure("GATEWAY_PORT 必须是 1 到 65535 的整数") from None
    require(1 <= port <= 65535, "GATEWAY_PORT 必须是 1 到 65535 的整数")

    client = GatewayClient(port)
    today = shanghai_today()

    patient_id, patient_token = register_patient(client)
    progress(f"已注册一次性患者 {patient_id}")

    doctor_token, doctor_id, doctor_username, slot = login_and_select_doctor(client, today, patient_token)
    progress(f"已登录医生 {doctor_id}，选择当天号源 {slot['slot_id']}")

    appointment = book_today_appointment(client, patient_token, [slot])
    appointment_id = appointment["appointment_id"]
    progress(f"预约成功 {appointment_id}")

    before_checkin = client.raw(
        "GET",
        f"{API_PREFIX}/appointments/{urllib.parse.quote(appointment_id, safe='')}/queue",
        token=patient_token,
    )
    require(not before_checkin.succeeded, "未报到患者不应能查询叫号队列")

    checkin_response = client.raw(
        "POST",
        f"{API_PREFIX}/appointments/{urllib.parse.quote(appointment_id, safe='')}/check-in",
        token=patient_token,
        headers={"X-Request-ID": request_id("checkin")},
    )
    checked_in = object_value(client.data(checkin_response, "预约报到"), "报到 data")
    require(checked_in.get("appointment_id") == appointment_id, "报到返回的预约编号不一致")

    waiting_queue = patient_queue(client, patient_token, appointment_id)
    require(waiting_queue["queue_status"] == "WAITING", "报到后患者叫号状态应为 WAITING")
    require(waiting_queue["ahead_count"] == 0, "所选空闲医生报到后 ahead_count 应为 0")
    initial_doctor_items = doctor_call_queue(client, doctor_token)
    mine = [item for item in initial_doctor_items if item["appointment_id"] == appointment_id]
    require(len(mine) == 1 and mine[0]["queue_status"] == "WAITING", "医生叫号队列未包含已报到患者")

    call_next_id = request_id("call-next")
    call_next_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/call-next",
        token=doctor_token,
        headers={"X-Request-ID": call_next_id},
    )
    first_call = validate_queue(
        client.data(call_next_response, "医生叫下一位"),
        "call-next 返回队列",
        appointment_id,
    )
    require(first_call["queue_status"] == "CALLED", "call-next 后状态应为 CALLED")

    retry_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/call-next",
        token=doctor_token,
        headers={"X-Request-ID": call_next_id},
    )
    retried_call = validate_queue(
        client.data(retry_response, "重试医生叫下一位"),
        "call-next 重试返回队列",
        appointment_id,
    )
    require(
        retried_call["queue_status"] == "CALLED"
        and retried_call["called_at_ms"] == first_call["called_at_ms"],
        "相同 X-Request-ID 重试 call-next 不应重复叫号或改变叫号时间",
    )
    assert_called_once(doctor_call_queue(client, doctor_token), appointment_id)

    recall_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/appointments/{urllib.parse.quote(appointment_id, safe='')}/call",
        token=doctor_token,
        headers={"X-Request-ID": request_id("recall")},
    )
    recalled = validate_queue(
        client.data(recall_response, "重呼当前患者"),
        "重呼返回队列",
        appointment_id,
    )
    require(recalled["queue_status"] == "CALLED", "重呼后状态应为 CALLED")
    assert_called_once(doctor_call_queue(client, doctor_token), appointment_id)
    called_view = patient_queue(client, patient_token, appointment_id)
    require(called_view["queue_status"] == "CALLED", "患者端未直接看到 CALLED")

    skip_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/appointments/{urllib.parse.quote(appointment_id, safe='')}/skip",
        token=doctor_token,
        headers={"X-Request-ID": request_id("skip")},
    )
    skipped = validate_queue(client.data(skip_response, "过号"), "过号返回队列", appointment_id)
    require(skipped["queue_status"] == "SKIPPED", "过号后状态应为 SKIPPED")
    require(
        all(item["queue_status"] != "CALLED" for item in doctor_call_queue(client, doctor_token)),
        "过号后医生队列仍存在 CALLED 患者",
    )

    requeue_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/appointments/{urllib.parse.quote(appointment_id, safe='')}/requeue",
        token=doctor_token,
        headers={"X-Request-ID": request_id("requeue")},
    )
    requeued = validate_queue(
        client.data(requeue_response, "过号后重排"),
        "重排返回队列",
        appointment_id,
    )
    require(requeued["queue_status"] == "WAITING", "过号重排后状态应为 WAITING")
    requeued_view = patient_queue(client, patient_token, appointment_id)
    require(requeued_view["queue_status"] == "WAITING", "患者端未看到重排后的 WAITING")
    after_requeue_items = doctor_call_queue(client, doctor_token)
    other_waiting = [
        item
        for item in after_requeue_items
        if item["appointment_id"] != appointment_id and item["queue_status"] == "WAITING"
    ]
    require(
        requeued_view["ahead_count"] == len(other_waiting),
        "过号重排后患者应排在全部 WAITING 患者末尾",
    )

    second_call_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/appointments/{urllib.parse.quote(appointment_id, safe='')}/call",
        token=doctor_token,
        headers={"X-Request-ID": request_id("call-again")},
    )
    second_call = validate_queue(
        client.data(second_call_response, "重排后再次叫号"),
        "再次叫号返回队列",
        appointment_id,
    )
    require(second_call["queue_status"] == "CALLED", "重排后再次叫号状态应为 CALLED")

    start_encounter_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/appointments/{urllib.parse.quote(appointment_id, safe='')}/start",
        token=doctor_token,
        headers={"X-Request-ID": request_id("start-encounter")},
    )
    encounter = object_value(client.data(start_encounter_response, "开始接诊"), "接诊 data")
    encounter_id = string_value(encounter.get("encounter_id"), "encounter_id")
    require(encounter.get("appointment_id") == appointment_id, "接诊返回的预约编号不一致")
    require(encounter.get("patient_id") == patient_id, "接诊返回的患者编号不一致")
    require(encounter.get("doctor_id") == doctor_id, "接诊返回的医生编号不一致")
    require(encounter.get("status") == "IN_PROGRESS", "开始接诊后状态应为 IN_PROGRESS")
    progress(f"开始接诊 {encounter_id}")

    in_progress_queue = patient_queue(client, patient_token, appointment_id)
    require(in_progress_queue["queue_status"] == "IN_PROGRESS", "接诊后患者叫号状态应为 IN_PROGRESS")

    catalog_response = client.raw("GET", f"{API_PREFIX}/doctor/exam-catalog", token=doctor_token)
    catalog = object_value(client.data(catalog_response, "读取检查目录"), "检查目录 data")
    catalog_items = list_value(catalog.get("items"), "检查目录 items")
    main_catalog = catalog_entry(catalog_items, "CBC")
    main_price = main_catalog["price_cents"]
    refund_test = os.environ.get("EXAM_REFUND_TEST") == "1"
    auto_test = os.environ.get("EXAM_AUTO_TEST") == "1"
    main_exam: Dict[str, Any]

    if auto_test:
        progress("开启检查自动建单、自动扣款与兼容缴费验收分支")
        auto_catalog = extra_catalog_entry(catalog_items, "CBC")
        auto_price = auto_catalog["price_cents"]
        initial_balance, initial_auto_deduct = account_balance_and_auto_deduct(
            client,
            patient_token,
            "读取自动扣款验收前账户",
        )
        require(initial_balance < auto_price, "当前余额过高，无法用一笔充值精确覆盖检查费")

        set_auto_deduct(client, patient_token, False)
        cancel_exam = create_exam_order(
            client,
            doctor_token,
            encounter_id,
            appointment_id,
            patient_id,
            doctor_id,
            auto_catalog["code"],
        )
        cancel_exam = wait_for_exam_binding(client, patient_token, cancel_exam["exam_id"])
        cancel_order_no = string_value(cancel_exam.get("order_no"), "撤销检查单 order_no")
        cancel_order = billing_exam_order(
            client,
            patient_token,
            cancel_exam,
            cancel_order_no,
            "读取医生撤销前检查订单",
        )
        require(cancel_order["status"] == "UNPAID", "关闭自动扣款后检查订单应为 UNPAID")

        cancel_exam_order_by_doctor(
            client,
            doctor_token,
            cancel_exam["exam_id"],
            "联合验收自动建单撤销",
        )
        cancelled_exam = wait_for_exam_status(
            client,
            patient_token,
            cancel_exam["exam_id"],
            "CANCELLED",
        )
        require(
            optional_text(cancelled_exam.get("billing_status"), "撤销检查单 billing_status")
            == "CANCELLED",
            "医生撤销后检查单 billing_status 应为 CANCELLED",
        )
        cancelled_order = wait_for_billing_order_status(
            client,
            patient_token,
            cancel_exam,
            cancel_order_no,
            "CANCELLED",
        )
        require(cancelled_order["status"] == "CANCELLED", "医生撤销后检查订单应为 CANCELLED")

        set_auto_deduct(client, patient_token, True)
        recharge_cents = auto_price - initial_balance
        recharged_balance = recharge_account(client, patient_token, recharge_cents)
        require(recharged_balance == auto_price, "精确充值后余额应恰好等于检查费")

        auto_exam = create_exam_order(
            client,
            doctor_token,
            encounter_id,
            appointment_id,
            patient_id,
            doctor_id,
            auto_catalog["code"],
        )
        auto_exam = wait_for_exam_binding(client, patient_token, auto_exam["exam_id"])
        auto_order_no = string_value(auto_exam.get("order_no"), "自动扣款检查单 order_no")
        auto_paid = wait_for_billing_order_status(
            client,
            patient_token,
            auto_exam,
            auto_order_no,
            "PAID",
        )
        require(auto_paid.get("balance_paid_cents") == auto_price, "自动扣款未全额使用余额")
        require(auto_paid.get("channel_paid_cents") == 0, "自动扣款不应产生渠道支付")
        require(not auto_paid.get("pickup_code"), "检查自动扣款后不应生成取药码")
        wait_for_exam_status(client, patient_token, auto_exam["exam_id"], "PAID")

        legacy_pay_id = request_id("legacy-exam-pay")
        for attempt in range(2):
            retry_response = client.raw(
                "POST",
                f"{API_PREFIX}/exam-orders/{urllib.parse.quote(auto_exam['exam_id'], safe='')}/pay",
                token=patient_token,
                headers={"X-Request-ID": legacy_pay_id},
                body={"channel": "mockpay", "use_balance": True},
            )
            retried_exam = validate_exam(
                client.data(retry_response, f"兼容缴费 URL 重试 {attempt + 1}"),
                "兼容缴费 URL 重试返回 Exam",
            )
            require(retried_exam["status"] == "PAID", "兼容缴费 URL 重试后检查应保持 PAID")

        paid_balance, paid_ledgers = billing_account(client, patient_token, "读取自动扣款后余额")
        require(paid_balance == 0, "自动扣款后账户余额应为零")
        require(
            sum(
                ledger.get("change_type") == "ORDER_PAY"
                and ledger.get("related_order_no") == auto_order_no
                and ledger.get("delta_cents") == -auto_price
                for ledger in paid_ledgers
            )
            == 1,
            "自动扣款及兼容缴费重试只应产生一笔 ORDER_PAY",
        )
        require(
            any(
                ledger.get("change_type") == "RECHARGE"
                and ledger.get("delta_cents") == recharge_cents
                and ledger.get("balance_after_cents") == auto_price
                and ledger.get("related_order_no") == ""
                for ledger in paid_ledgers
            ),
            "精确充值流水参数不正确",
        )

        refunded = refund_billing_exam_order(
            client,
            patient_token,
            auto_exam,
            auto_order_no,
            "联合验收受理前自动扣款退款",
        )
        require(refunded["status"] == "REFUNDED", "自动扣款检查退款后订单应为 REFUNDED")
        require(refunded.get("current_balance_cents") == auto_price, "退款后余额应恢复为检查费")
        wait_for_exam_status(client, patient_token, auto_exam["exam_id"], "CANCELLED")

        refunded_balance, refunded_ledgers = billing_account(client, patient_token, "读取自动扣款退款后余额")
        require(refunded_balance == auto_price, "自动扣款退款后账户余额不正确")
        require(
            any(
                ledger.get("change_type") == "ORDER_REFUND"
                and ledger.get("related_order_no") == auto_order_no
                and ledger.get("delta_cents") == auto_price
                for ledger in refunded_ledgers
            ),
            "自动扣款退款流水参数不正确",
        )

        restored_balance = withdraw_account(client, patient_token, recharge_cents)
        require(restored_balance == initial_balance, "提现充值差额后未恢复原余额")
        set_auto_deduct(client, patient_token, initial_auto_deduct)
        final_balance, final_ledgers = billing_account(client, patient_token, "读取提现后流水")
        require(final_balance == initial_balance, "自动扣款验收后未恢复原余额")
        require(
            any(
                ledger.get("change_type") == "BALANCE_WITHDRAW"
                and ledger.get("delta_cents") == -recharge_cents
                and ledger.get("balance_after_cents") == initial_balance
                and ledger.get("related_order_no") == ""
                and ledger.get("remark") == "REFUNDED"
                for ledger in final_ledgers
            ),
            "提现流水参数不正确",
        )
        progress("自动建单撤销、自动扣款、兼容缴费重试及退款验收完成，账户已恢复")

    if refund_test:
        progress("开启检查费退款与混合支付验收分支")
        extra_catalog = extra_catalog_entry(catalog_items, "CBC")
        extra_exam = create_exam_order(
            client,
            doctor_token,
            encounter_id,
            appointment_id,
            patient_id,
            doctor_id,
            extra_catalog["code"],
        )
        extra_exam = wait_for_exam_binding(client, patient_token, extra_exam["exam_id"])
        extra_order_no = string_value(extra_exam.get("order_no"), "附加检查单 order_no")
        extra_unpaid = billing_exam_order(
            client,
            patient_token,
            extra_exam,
            extra_order_no,
            "读取待充值检查订单",
        )
        require(extra_unpaid["status"] == "UNPAID", "附加检查在充值前应为 UNPAID")

        account_before, _ = billing_account(client, patient_token, "读取退款前余额")
        headroom = min(main_price, extra_catalog["price_cents"]) - account_before - 1
        desired_recharge = min(main_price, extra_catalog["price_cents"]) // 2
        recharge_cents = min(desired_recharge, headroom)
        require(recharge_cents > 0, "当前余额过高，无法构造检查费混合支付场景")
        recharged_balance = recharge_account(client, patient_token, recharge_cents)
        require(
            recharged_balance == account_before + recharge_cents,
            "充值后余额未按充值金额增加",
        )

        main_exam = create_exam_order(
            client,
            doctor_token,
            encounter_id,
            appointment_id,
            patient_id,
            doctor_id,
            "CBC",
        )
        main_exam = wait_for_exam_binding(client, patient_token, main_exam["exam_id"])
        main_order_no = string_value(main_exam.get("order_no"), "主检查单 order_no")

        wait_for_session_exam_orders(
            client,
            patient_token,
            encounter_id,
            [extra_exam, main_exam],
        )
        require(extra_order_no != main_order_no, "同一就诊的多项检查应分别生成订单")

        extra_paid = pay_billing_exam_order(
            client,
            patient_token,
            extra_exam,
            extra_order_no,
            use_balance=True,
        )
        extra_balance_paid = int_value(extra_paid.get("balance_paid_cents"), "附加检查余额支付")
        extra_channel_paid = int_value(extra_paid.get("channel_paid_cents"), "附加检查渠道支付")
        require(extra_balance_paid == recharged_balance, "混合支付未优先使用全部可用余额")
        require(
            extra_channel_paid == extra_paid["total_amount_cents"] - recharged_balance,
            "混合支付渠道补差金额不正确",
        )
        require(extra_channel_paid > 0, "混合支付场景必须产生渠道补差")
        wait_for_exam_status(client, patient_token, extra_exam["exam_id"], "PAID")
        wait_for_formal_task(client, patient_token, extra_exam["exam_id"])

        extra_refunded = refund_billing_exam_order(
            client,
            patient_token,
            extra_exam,
            extra_order_no,
            "联合验收受理前退检查费",
        )
        require(extra_refunded["status"] == "REFUNDED", "检查退款后统一订单应为 REFUNDED")
        require(
            extra_refunded.get("current_balance_cents") == recharged_balance,
            "检查退款后返回余额不正确",
        )

        refunded_balance, refunded_ledgers = billing_account(client, patient_token, "读取退款后余额")
        require(
            refunded_balance == recharged_balance,
            "退款后账户余额未退回预存支付部分",
        )
        require(
            any(
                ledger.get("change_type") == "ORDER_REFUND"
                and ledger.get("related_order_no") == extra_order_no
                and ledger.get("delta_cents") == extra_balance_paid
                for ledger in refunded_ledgers
            ),
            "退款流水缺少对应的 ORDER_REFUND 回款记录",
        )
        wait_for_exam_status(client, patient_token, extra_exam["exam_id"], "CANCELLED")
        wait_for_journey_task_status(client, patient_token, extra_exam["exam_id"], "CANCELLED")
        progress("退款后检查与导航任务均已撤销，继续主检查签署流程")
    else:
        main_exam = create_exam_order(
            client,
            doctor_token,
            encounter_id,
            appointment_id,
            patient_id,
            doctor_id,
            "CBC",
        )
        main_exam = wait_for_exam_binding(client, patient_token, main_exam["exam_id"])
        main_order_no = string_value(main_exam.get("order_no"), "主检查单 order_no")
        wait_for_session_exam_orders(client, patient_token, encounter_id, [main_exam])

    exam_id = main_exam["exam_id"]
    progress(f"已开检查 {exam_id}")
    main_unified_order = billing_exam_order(
        client,
        patient_token,
        main_exam,
        main_order_no,
        "读取主检查统一订单",
    )
    require(main_unified_order["status"] in {"UNPAID", "PAID"}, "主检查统一订单状态异常")
    paid_order = pay_billing_exam_order(
        client,
        patient_token,
        main_exam,
        main_order_no,
        use_balance=True,
    )
    require(paid_order["status"] == "PAID", "主检查统一支付后订单应为 PAID")
    paid = wait_for_exam_status(client, patient_token, exam_id, "PAID")
    require(
        int_value(paid.get("paid_at_ms"), "paid_at_ms", nullable=True) is not None,
        "缴费后 paid_at_ms 不能为空",
    )

    task = wait_for_formal_task(client, patient_token, exam_id)
    require(task["task_id"] == exam_id, "Journey 中正式任务编号应与检查单编号一致")

    start_location, navigation_version = choose_start_location(client, patient_token, "blood")
    start_response = client.raw(
        "POST",
        f"{API_PREFIX}/journey/start",
        token=patient_token,
        headers={"X-Request-ID": request_id("journey-start")},
        body={"current_location": start_location},
    )
    started_journey = object_value(client.data(start_response, "开始检查流程"), "Journey start data")
    require(started_journey.get("status") == "ACTIVE", "start 后 Journey 状态应为 ACTIVE")
    started_task = object_value(started_journey.get("current_task"), "Journey current_task")
    require(started_task.get("task_id") == exam_id, "Journey 当前任务不是本次正式检查任务")

    view_response = client.raw("GET", f"{API_PREFIX}/journey/view", token=patient_token)
    journey_view = object_value(client.data(view_response, "读取检查流程视图"), "Journey view data")
    require(journey_view.get("status") == "ACTIVE", "view 后 Journey 状态应为 ACTIVE")
    require(journey_view.get("current_location") == start_location, "Journey 起点与 start 请求不一致")
    plan = object_value(journey_view.get("plan"), "Journey plan")
    plan_id = string_value(plan.get("plan_id"), "plan_id")
    revision = int_value(plan.get("revision"), "plan.revision", minimum=1)
    require(revision is not None, "plan.revision 不能为空")
    current_task = object_value(journey_view.get("current_task"), "Journey current_task")
    require(current_task.get("task_id") == exam_id, "view 当前任务不是本次正式检查任务")
    require(current_task.get("room_id") == "blood", "CBC 正式任务目标应为 blood")

    plan_version = plan.get("navigation_cost_version")
    if plan_version is not None:
        plan_version = string_value(plan_version, "plan.navigation_cost_version")
    route_response = path_request(client, patient_token, start_location, "blood", plan_version or navigation_version)
    validate_navigation_path(
        client.data(route_response, "规划检查导航路径"),
        "检查导航路径",
    )

    step = {"plan_id": plan_id, "revision": revision, "task_id": exam_id}
    arrival_response = client.raw(
        "POST",
        f"{API_PREFIX}/journey/arrivals",
        token=patient_token,
        headers={"X-Request-ID": request_id("journey-arrival")},
        body=step,
    )
    arrived_journey = object_value(client.data(arrival_response, "检查到达报到"), "Journey arrivals data")
    require(arrived_journey.get("status") == "ACTIVE", "arrivals 后 Journey 状态应为 ACTIVE")

    arrival_view_response = client.raw("GET", f"{API_PREFIX}/journey/view", token=patient_token)
    arrival_view = object_value(client.data(arrival_view_response, "读取到达后流程视图"), "Journey view data")
    arrived_task = object_value(arrival_view.get("current_task"), "到达后 current_task")
    require(arrived_task.get("task_id") == exam_id, "到达后当前任务发生变化")
    require(
        int_value(arrived_task.get("arrived_at_ms"), "arrived_at_ms", nullable=True) is not None,
        "arrivals 后 arrived_at_ms 不能为空",
    )

    completion_response = client.raw(
        "POST",
        f"{API_PREFIX}/journey/completions",
        token=patient_token,
        headers={"X-Request-ID": request_id("patient-complete")},
        body=step,
    )
    require(not completion_response.succeeded, "正式检查任务不应允许患者通过 journey/completions 完成")
    after_denied_response = client.raw("GET", f"{API_PREFIX}/journey/view", token=patient_token)
    after_denied = object_value(client.data(after_denied_response, "复核患者完成拦截"), "Journey view data")
    denied_tasks = list_value(after_denied.get("tasks"), "Journey view tasks")
    denied_task = next(
        (
            object_value(item, "Journey view task")
            for item in denied_tasks
            if isinstance(item, dict) and item.get("task_id") == exam_id
        ),
        None,
    )
    require(denied_task is not None and denied_task.get("status") == "PENDING", "患者完成请求失败后任务状态仍应为 PENDING")

    lab_base = f"{API_PREFIX}/lab/exam-orders/{urllib.parse.quote(exam_id, safe='')}"
    lab_called = lab_action(client, lab_token, "POST", f"{lab_base}/call", "检验科叫号")
    require(lab_called["status"] == "PAID", "检验科叫号后检查状态应保持 PAID")
    require(int_value(lab_called.get("called_at_ms"), "called_at_ms", nullable=True) is not None, "检验科叫号后 called_at_ms 不能为空")
    require(lab_called.get("performed_at_ms") is None, "尚未采样时 performed_at_ms 应为 null")

    patient_exam_response = client.raw(
        "GET",
        f"{API_PREFIX}/exam-orders/{urllib.parse.quote(exam_id, safe='')}",
        token=patient_token,
    )
    patient_exam = validate_exam(client.data(patient_exam_response, "患者查看检验叫号"), "患者检查单")
    require(patient_exam["status"] == "PAID", "患者端看到的叫号检查状态应为 PAID")
    require(
        patient_exam["called_at_ms"] == lab_called["called_at_ms"],
        "患者端未直接看到检验科叫号时间",
    )

    accepted = lab_action(client, lab_token, "POST", f"{lab_base}/accept", "检验科受理")
    require(accepted["status"] == "ACCEPTED", "受理后检查状态应为 ACCEPTED")

    if refund_test:
        forged_refund = client.raw(
            "POST",
            f"/v1/billing/orders/{urllib.parse.quote(main_order_no, safe='')}/refund",
            token=patient_token,
            headers={"X-Request-ID": request_id("forged-exam-refund")},
            body={"reason": "联合验收越权退款", "exam_refund_authorized": True},
        )
        require(not forged_refund.succeeded, "检查受理后患者伪造退款授权不应成功")
        unchanged_order = billing_exam_order(
            client,
            patient_token,
            main_exam,
            main_order_no,
            "复核越权退款后的检查订单",
        )
        require(unchanged_order["status"] == "PAID", "越权退款失败后检查订单应保持 PAID")
        unchanged_exam = patient_exam_detail(client, patient_token, exam_id, "复核越权退款后的检查单")
        require(unchanged_exam["status"] == "ACCEPTED", "越权退款失败后检查状态应保持 ACCEPTED")

    performed = lab_action(client, lab_token, "POST", f"{lab_base}/perform", "检验科完成采样")
    require(performed["status"] == "PERFORMED", "采样完成后检查状态应为 PERFORMED")
    require(int_value(performed.get("performed_at_ms"), "performed_at_ms", nullable=True) is not None, "采样完成后 performed_at_ms 不能为空")

    wait_for_completed_journey(client, patient_token, exam_id)

    published = lab_action(
        client,
        lab_token,
        "POST",
        f"{lab_base}/publish",
        "检验科发布报告",
        body={"summary": "联合验收报告结论", "report_text": "本报告由联合验收脚本通过真实接口生成。"},
    )
    require(published["status"] == "PUBLISHED", "发布后检查状态应为 PUBLISHED")

    review_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/exam-orders/{urllib.parse.quote(exam_id, safe='')}/review",
        token=doctor_token,
        headers={"X-Request-ID": request_id("review-report")},
    )
    reviewed = validate_exam(client.data(review_response, "医生阅览报告"), "阅览报告返回 Exam")
    require(reviewed["status"] == "REVIEWED", "医生阅览后检查状态应为 REVIEWED")

    detail_response = client.raw(
        "GET",
        f"{API_PREFIX}/doctor/encounters/{urllib.parse.quote(encounter_id, safe='')}",
        token=doctor_token,
    )
    current_encounter = object_value(client.data(detail_response, "读取接诊病历"), "Encounter data")
    version = int_value(current_encounter.get("version"), "encounter.version")
    require(version is not None, "encounter.version 不能为空")
    require(current_encounter.get("status") == "IN_PROGRESS", "签署前病历状态应为 IN_PROGRESS")

    sign_response = client.raw(
        "POST",
        f"{API_PREFIX}/doctor/encounters/{urllib.parse.quote(encounter_id, safe='')}/sign",
        token=doctor_token,
        headers={"X-Request-ID": request_id("sign-record")},
        body={
            "version": version,
            "chief_complaint": "联合验收主诉",
            "diagnosis": "联合验收诊断",
            "treatment": "完成检查并确认报告后签署",
        },
    )
    signed = object_value(client.data(sign_response, "签署门诊病历"), "签署病历 data")
    require(signed.get("encounter_id") == encounter_id, "签署返回的病历编号不一致")
    require(signed.get("status") == "COMPLETED", "签署后病历状态应为 COMPLETED")
    require(
        int_value(signed.get("version"), "signed.version") == version + 1,
        "签署后病历版本应递增 1",
    )

    records_response = client.raw("GET", f"{API_PREFIX}/outpatient-records?limit=20&offset=0", token=patient_token)
    records = object_value(client.data(records_response, "患者查询门诊病历列表"), "门诊病历列表 data")
    record_items = list_value(records.get("items"), "门诊病历 items")
    record = next(
        (
            object_value(item, "门诊病历 item")
            for item in record_items
            if isinstance(item, dict)
            and (item.get("document_id") == encounter_id or item.get("id") == encounter_id)
        ),
        None,
    )
    require(record is not None, "患者门诊病历列表未找到本次签署病历")
    require(record.get("status") == "COMPLETED", "患者病历列表中的状态应为 COMPLETED")

    record_detail_response = client.raw(
        "GET",
        f"{API_PREFIX}/outpatient-records/{urllib.parse.quote(encounter_id, safe='')}",
        token=patient_token,
    )
    record_detail = object_value(client.data(record_detail_response, "患者查询门诊病历详情"), "门诊病历详情")
    require(
        record_detail.get("document_id") == encounter_id or record_detail.get("id") == encounter_id,
        "患者病历详情编号不一致",
    )
    require(record_detail.get("status") == "COMPLETED", "患者病历详情状态应为 COMPLETED")
    require(record_detail.get("diagnosis") == "联合验收诊断", "患者病历详情未包含已签署诊断")

    progress("全部验收通过")
    print(
        json.dumps(
            {
                "patient_id": patient_id,
                "doctor_id": doctor_id,
                "doctor_username": doctor_username,
                "appointment_id": appointment_id,
                "encounter_id": encounter_id,
                "exam_id": exam_id,
                "final_exam_status": reviewed["status"],
                "final_journey_status": "COMPLETED",
                "patient_record_status": record_detail["status"],
            },
            ensure_ascii=False,
        )
    )


def main() -> int:
    try:
        run()
        return 0
    except CheckFailure as error:
        print(f"[joint-workflow] 验收失败：{error}", file=sys.stderr, flush=True)
        return 1
    except KeyboardInterrupt:
        print("[joint-workflow] 已中断", file=sys.stderr, flush=True)
        return 130


if __name__ == "__main__":
    raise SystemExit(main())
