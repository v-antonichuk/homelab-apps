"""Translate one TrueNAS app into a Spec for a homelab-apps chart.

Port of bedrock-console internal/store/template.go and the blocker rules of recipe.go. Only top-level
calls on the main container count: anything inside {% if %} or {% for %} is optional in TrueNAS too.
Ports are read at any depth (TrueNAS often declares them under "if not host network").
"""
from __future__ import annotations

import re
from dataclasses import dataclass, field

import yaml

from questions import field as question_field
from sources import Sources, lookup, parse_questions, split_args

STATEMENT = re.compile(r"\{%-?\s*(.*?)\s*-?%\}", re.S)
SET_DEP = re.compile(r"^set\s+\w+\s*=\s*tpl\.deps\.(\w+)\(")
SET_CONTAINER = re.compile(r"^set\s+(\w+)\s*=\s*tpl\.add_container\((.*)\)$", re.S)
DO_CALL = re.compile(r"^do\s+(\w+)\.([\w.]+)\((.*)\)$", re.S)
STORAGE_REF = re.compile(r"^values\.storage\.(\w+)$")
CONTAINER_ARG = re.compile(r'"container_port":\s*([^,}]+)')
NETWORK_REF = re.compile(r"^values\.network\.(\w+)$")
INLINE_TYPE = re.compile(r'^\{\s*"type":\s*"(\w+)"')
OPENS = {"if", "for", "macro", "call", "filter", "with"}
CLOSES = {"endif", "endfor", "endmacro", "endcall", "endfilter", "endwith"}

# Container features a namespace under Pod Security baseline (no host access) cannot give.
BLOCKING = {
    "add_docker_socket": "needs the Docker socket", "devices.add_device": "needs host devices",
    "set_privileged": "runs privileged", "set_network_mode": "needs host networking",
    "set_pid_mode": "shares the host process namespace", "set_ipc_mode": "shares the host IPC namespace",
    "add_udev": "needs udev", "add_tun_device": "needs /dev/net/tun", "add_snd_device": "needs sound devices",
    "sysctls.add": "sets kernel parameters", "configs.add": "needs generated config files",
    "add_device_cgroup_rule": "needs device access",
}
# Capabilities Pod Security baseline lets a container add.
BASELINE_CAPS = {"AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD",
                 "NET_BIND_SERVICE", "SETFCAP", "SETGID", "SETPCAP", "SETUID", "SYS_CHROOT"}
# Dependency helpers that need no container of their own here (fsGroup replaces perms).
HELPER_DEPS = {"perms"}


@dataclass
class Volume:
    name: str
    path: str
    temp: bool = False


@dataclass
class Spec:
    image: str = ""
    tag: str = ""
    port: int = 0
    uid: int = 568
    gid: int = 568
    run_as_user: bool = False
    env: dict[str, str] = field(default_factory=dict)
    command: list[str] = field(default_factory=list)
    args: list[str] = field(default_factory=list)
    caps: list[str] = field(default_factory=list)
    volumes: list[Volume] = field(default_factory=list)
    blockers: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)
    questions: list[dict] = field(default_factory=list)  # install-form fields (questions.py)


def translate(name: str, ix_values: str, questions: str, template: str,
              uid: int = 568, gid: int = 568) -> Spec:
    iv = yaml.safe_load(ix_values) or {}
    qs = parse_questions(questions)
    spec = Spec(uid=uid, gid=gid)
    has_run_as = lookup(qs, ["run_as", "user"])[1]
    for key, attr in (("user", "uid"), ("group", "gid")):
        value, ok = lookup(qs, ["run_as", key])
        if ok and isinstance(value, int) and not isinstance(value, bool):
            setattr(spec, attr, value)
    src = Sources(qs, iv.get("consts") or {}, spec.uid, spec.gid)

    if not iv.get("skip_generic_variables"):
        spec.env.update({"TZ": "", "UMASK": "002", "UMASK_SET": "002"})
        if has_run_as:
            spec.env.update({k: str(spec.uid) for k in ("PUID", "UID", "USER_ID")})
            spec.env.update({k: str(spec.gid) for k in ("PGID", "GID", "GROUP_ID")})
    image_key = _walk(spec, template, src)

    # The main container's image; other images are alternatives (e.g. plex_pass) or extra containers,
    # which _walk reports through add_container and tpl.deps.
    main = (iv.get("images") or {}).get(image_key) or {}
    if not main.get("repository"):
        spec.blockers.append("has no main image")
    else:
        spec.image, spec.tag = main["repository"], str(main.get("tag", ""))

    for cap in spec.caps:
        if cap not in BASELINE_CAPS:
            spec.blockers.append("needs capability " + cap)
    if spec.port == 0:
        spec.blockers.append("has no network port")
    spec.blockers = list(dict.fromkeys(spec.blockers))
    return spec


def _walk(spec: Spec, template: str, src: Sources) -> str:
    """Read the main container's calls; returns its image key. Calls inside {% if %} are optional, but
    a blocking feature counts when every enclosing condition is on by default."""
    stack: list[bool | None] = []
    containers, main_var, image_key = 0, "", "image"
    state = {"ports": [], "cmd_unread": False, "depth": 0}
    for stmt in (m.strip() for m in STATEMENT.findall(template)):
        word = (stmt.split() or [""])[0]
        if word in OPENS:
            stack.append(_default_on(stmt[2:], src) if word == "if" else None)
            continue
        if word in ("elif", "else"):
            if stack:
                stack[-1] = False if word == "else" and stack[-1] else None
            continue
        if word in CLOSES:
            if stack:
                stack.pop()
            continue
        active = not stack or all(stack)
        if dep := SET_DEP.match(stmt):
            if dep.group(1) not in HELPER_DEPS and active:
                spec.blockers.append(f"needs {dep.group(1)} (extra container)")
            continue
        if c := SET_CONTAINER.match(stmt):
            containers += 1
            if not main_var:
                main_var = c.group(1)
                args = split_args(c.group(2))
                key, ok = src.resolve(args[1]) if len(args) > 1 else ("image", True)
                image_key = key if ok else ""
            continue
        call = DO_CALL.match(stmt)
        if not call or not main_var or call.group(1) != main_var:
            continue
        if stack and call.group(2) != "add_port":
            if call.group(2) in BLOCKING and active:
                spec.blockers.append(BLOCKING[call.group(2)] + " (on by default)")
            continue
        state["depth"] = len(stack)
        _call(spec, call.group(2), split_args(call.group(3)), src, state)
    spec.port = _pick_port(state["ports"])
    if containers > 1:
        spec.blockers.append("runs several containers")
    if state["cmd_unread"]:
        spec.blockers.append("starts with a command that cannot be read")
    return image_key


def _default_on(expr: str, src: Sources) -> bool | None:
    """Whether an {% if %} condition holds with default settings; None when it cannot be read."""
    expr = expr.strip()
    negate = expr.startswith("not ")
    value, ok = src.resolve(expr[4:] if negate else expr)
    if not ok:
        return None
    return (value not in ("", "false", "0", "None")) != negate


def _call(spec: Spec, method: str, args: list[str], src: Sources, state: dict) -> None:
    if method in BLOCKING:
        spec.blockers.append(BLOCKING[method])
    elif method == "set_user":
        spec.run_as_user = True
    elif method == "environment.add_env" and len(args) == 2:
        key, ok_key = src.resolve(args[0])
        value, ok_value = src.resolve(args[1])
        if not ok_key:
            return
        if (q := question_field(key, args[1], src.questions)) and all(x["env"] != key for x in spec.questions):
            spec.questions.append(q)
        if ok_value:
            spec.env[key] = value
        else:
            spec.warnings.append(f"TrueNAS sets {key} from a setting that cannot be read; add it if needed.")
    elif method == "add_storage":
        _storage(spec, args, src)
    elif method == "add_port":
        _port(spec, args, src, state)
    elif method == "add_caps":
        caps, ok = src.list(",".join(args))
        if not ok:
            spec.blockers.append("asks for capabilities that cannot be read")
        spec.caps.extend(caps)
    elif method in ("set_command", "set_entrypoint"):
        values, ok = src.list(",".join(args))
        if not ok:
            state["cmd_unread"] = True
        elif method == "set_command":
            spec.args = values
        else:
            spec.command = values


def _port(spec: Spec, args: list[str], src: Sources, state: dict) -> None:
    """Record a published port; the container port wins over the published one."""
    if not args:
        return
    ref = NETWORK_REF.match(args[0])
    if not ref:
        return
    expr = f"values.network.{ref.group(1)}.port_number"
    if len(args) > 1 and (m := CONTAINER_ARG.search(args[1])):
        expr = m.group(1)
    value, ok = src.resolve(expr)
    if ok and value.isdigit():
        state["ports"].append((ref.group(1), state["depth"], int(value)))


def _pick_port(ports: list[tuple[str, int, int]]) -> int:
    """web_port, else the first port outside any {% if %}, else the first; never an HTTPS port."""
    plain = [p for p in ports if "https" not in p[0]]
    for choose in (lambda p: p[0] == "web_port", lambda p: p[1] == 0, lambda p: True):
        if found := next((p for p in plain if choose(p)), None):
            return found[2]
    return 0


def _storage(spec: Spec, args: list[str], src: Sources) -> None:
    if len(args) != 2:
        return
    path, ok = src.resolve(args[0])
    if not ok or not path.startswith("/"):
        spec.warnings.append(f"A storage mount ({args[0]}) could not be read; add it if needed.")
        return
    if ref := STORAGE_REF.match(args[1]):
        kind, _ = lookup(src.questions, ["storage", ref.group(1), "type"])
        spec.volumes.append(Volume(volume_name(ref.group(1)), path, temp=kind == "tmpfs"))
        return
    # Inline volume, e.g. {"type": "tmpfs", "tmpfs_config": {...}}
    inline = INLINE_TYPE.search(args[1])
    kind = inline.group(1) if inline else ""
    if kind in ("tmpfs", "temporary", "anonymous"):
        spec.volumes.append(Volume(volume_name(path), path, temp=True))
    elif kind == "host_path":
        spec.blockers.append("mounts a host path")
    else:
        spec.warnings.append(f"A storage mount ({path}) could not be read; add it if needed.")


def volume_name(key: str) -> str:
    name = re.sub(r"[^a-z0-9]+", "-", key.lower()).strip("-")
    return name[:32].rstrip("-") or "data"
