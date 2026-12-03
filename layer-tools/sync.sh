#!/usr/bin/env bash
# sync.sh — копия утилиты слоя КПО из тега шаблона стратегии business-strategy-template (README.md рядом).
#
# Использование:
#   sync.sh <клон шаблона> <тег>   файлы тега (git show), manifest.json, учебный форк стека e2e test/fixtures/strategy/
#                                  (карта примера клиники с подготовкой и схемы слоя) и эталоны check --json и
#                                  index --json по нему в internal/platform/layertool/testdata/; утилите нужен Python
#                                  с PyYAML и jsonschema — python3, окружение скилла или PYTHON=<путь>
#   sync.sh --lock                 requirements.lock по requirements.txt утилиты: хэши колёс PyPI (сеть) — cp313
#                                  manylinux x86_64 и aarch64 и чистые колёса
#   sync.sh --check [<клон>]       без сети: файлы копии — те, что в manifest.json, номера форматов — в её схемах,
#                                  замок — те же пины, что requirements.txt, учебный форк — из копии; с клоном — ещё
#                                  файлы тега шаблона
#
# Коды выхода: 0 — OK; 1 — расхождение (--check); 2 — ошибка вызова или окружения.

set -euo pipefail
export LC_ALL=C.UTF-8

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
exec python3 -I -B - "$here" "$@" <<'PY'
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import urllib.request
from pathlib import Path

HERE = Path(sys.argv[1])
ARGS = sys.argv[2:]
REPO = HERE.parent
SKILLS = ".claude/skills/"
# Что берём из тега: утилита, её схемы, фикстуры и пример самопроверки; README, SKILL.md и references/ — нет.
PATHS = (
    "xpm-deep-dive/scripts/xpm.py",
    "xpm-deep-dive/scripts/requirements.txt",
    "xpm-deep-dive/scripts/prep",
    "xpm-deep-dive/scripts/fixtures",
    "xpm-deep-dive/schemas",
    "xpm-deep-dive/examples",
    "method-context/scripts/context.py",
    "method-context/schemas",
)
COPY_DIRS = ("xpm-deep-dive", "method-context")
# Номер формата — const схемы: ключ в корне файла слоя.
FORMATS = {
    "xpm": "xpm-deep-dive/schemas/map.schema.json",
    "xpm-prep": "xpm-deep-dive/schemas/prep.schema.json",
    "context": "method-context/schemas/context.schema.json",
}
FIRST_TAG = "v2.0.0"
REQUIREMENTS = HERE / "xpm-deep-dive" / "scripts" / "requirements.txt"
LOCK = HERE / "requirements.lock"
MANIFEST = HERE / "manifest.json"
TESTDATA = REPO / "internal" / "platform" / "layertool" / "testdata"
FIXTURE = REPO / "test" / "fixtures" / "strategy"
# Набор примеров шаблона и его карта для учебного форка: подготовка примера — у неё.
EXAMPLES = "clinic"
EXAMPLE = "zapis-k-vrachu"
WHEEL_ARCHES = ("x86_64", "aarch64")


def die(msg, code=2):
    print(f"sync.sh: {msg}", file=sys.stderr)
    sys.exit(code)


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def git(clone, *args) -> bytes:
    r = subprocess.run(["git", "-C", str(clone), *args], capture_output=True)
    if r.returncode != 0:
        die(f"git {' '.join(args)}: {r.stderr.decode(errors='replace').strip()}")
    return r.stdout


def version_key(tag: str):
    m = re.fullmatch(r"v(\d+)\.(\d+)\.(\d+)", tag)
    return tuple(int(x) for x in m.groups()) if m else None


def tag_files(clone, tag) -> dict:
    """Файлы PATHS в теге: путь копии → содержимое блоба как есть."""
    names = git(clone, "ls-tree", "-r", "-z", "--name-only", tag, "--", *(SKILLS + p for p in PATHS))
    files = {}
    for name in filter(None, names.decode().split("\0")):
        files[name[len(SKILLS):]] = git(clone, "show", "--no-textconv", f"{tag}:{name}")
    missing = [p for p in PATHS if not any(f == p or f.startswith(p + "/") for f in files)]
    if missing:
        die(f"в теге {tag} нет {', '.join(missing)}")
    return files


def copy_files() -> dict:
    """Файлы копии: путь от layer-tools/ → содержимое; у ссылки, байткода и __pycache__ — None: в копии их быть не
    должно, а rglob в ссылку на папку не заходит."""
    files = {}
    for top in COPY_DIRS:
        for p in sorted((HERE / top).rglob("*")):
            if p.is_symlink() or "__pycache__" in p.parts or p.suffix == ".pyc":
                files[p.relative_to(HERE).as_posix()] = None
            elif not p.is_dir():
                files[p.relative_to(HERE).as_posix()] = p.read_bytes()
    return files


def schema_version(data: bytes, key: str):
    try:
        return json.loads(data)["properties"][key]["const"]
    except (ValueError, KeyError, TypeError):
        return None


def fingerprints(clone, tag) -> dict:
    """Отпечатки схем тегов от FIRST_TAG до tag с тем же номером формата, что у tag."""
    tags = [t for t in git(clone, "tag", "-l", "v*").decode().split() if version_key(t)]
    tags = sorted((t for t in tags if version_key(FIRST_TAG) <= version_key(t) <= version_key(tag)), key=version_key)
    formats = {}
    for key, rel in FORMATS.items():
        current = schema_version(git(clone, "show", "--no-textconv", f"{tag}:{SKILLS}{rel}"), key)
        if not isinstance(current, int):
            die(f"{rel} тега {tag}: нет номера формата properties.{key}.const")
        known = {}
        for t in tags:
            r = subprocess.run(["git", "-C", str(clone), "show", "--no-textconv", f"{t}:{SKILLS}{rel}"],
                               capture_output=True)
            if r.returncode == 0 and schema_version(r.stdout, key) == current:
                known[t] = sha256(r.stdout)
        formats[key] = {"version": current, "schema": SKILLS + rel, "sha256": known}
    return formats


def fixture_files() -> dict:
    """Учебный форк стека e2e: путь в форке → файл копии — карта примера клиники в docs/xpm, её подготовка в state и
    схемы."""
    example = f"xpm-deep-dive/examples/{EXAMPLES}/{EXAMPLE}"
    files = {f"docs/xpm/{EXAMPLE}/map.yaml": f"{example}/map.yaml", f"docs/xpm/{EXAMPLE}/map.md": f"{example}/map.md",
             f".claude/skills/entrypoint/state/xpm/{EXAMPLE}/prep.yaml": f"{example}/prep.yaml"}
    files.update({SKILLS + rel: rel for rel in FORMATS.values()})
    return files


def utility_python() -> str:
    """PYTHON, иначе окружение скилла, как его ищет xpm.py, или python3. Утилиту sync.sh зовёт с -B и без её перезапуска
    в окружение скилла: перезапуск теряет -B, и байткод лёг бы в копию."""
    if os.environ.get("PYTHON"):
        return os.environ["PYTHON"]
    venv = Path(os.environ.get("XPM_HOME") or Path.home() / ".cache" / "xpm-deep-dive") / "venv" / "bin" / "python"
    return str(venv) if venv.is_file() else "python3"


def snap_examples():
    """Учебный форк из копии и эталоны check --json и index --json по нему: пути в выводе — от корня форка."""
    python = utility_python()
    xpm = HERE / "xpm-deep-dive" / "scripts" / "xpm.py"
    for dst, src in fixture_files().items():
        (FIXTURE / dst).parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(HERE / src, FIXTURE / dst)
    fork = FIXTURE.resolve()
    TESTDATA.mkdir(parents=True, exist_ok=True)
    for cmd in ("check", "index"):
        argv = [python, "-I", "-B", str(xpm), cmd, "--json", "--repo", str(fork),
                str(fork / "docs" / "xpm" / EXAMPLE / "map.yaml")]
        r = subprocess.run(argv, cwd=fork, capture_output=True,
                           env={**os.environ, "XPM_NOVENV": "1", "CONTEXT_NOVENV": "1"})
        if r.returncode not in (0, 1):
            die(f"xpm.py {cmd} примера: код {r.returncode}: {r.stderr.decode(errors='replace').strip()}")
        try:
            json.loads(r.stdout)
        except ValueError:
            die(f"xpm.py {cmd} примера: не JSON: {r.stdout[:200]!r}")
        if str(fork).encode() in r.stdout:
            die(f"xpm.py {cmd} примера: в выводе путь учебного форка — эталон зависел бы от машины")
        out = TESTDATA / f"{EXAMPLES}-{cmd}.json"
        out.write_bytes(r.stdout)
        print(f"эталон {out.relative_to(REPO)}: код {r.returncode}")


def sync(clone, tag):
    if not version_key(tag):
        die(f"тег {tag}: не vX.Y.Z")
    commit = git(clone, "rev-parse", "--verify", f"{tag}^{{commit}}").decode().strip()
    files = tag_files(clone, tag)
    for top in COPY_DIRS:
        shutil.rmtree(HERE / top, ignore_errors=True)
    for rel, data in files.items():
        p = HERE / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(data)
    manifest = {
        "template": "business-strategy-template",
        "tag": tag,
        "commit": commit,
        "formats": fingerprints(clone, tag),
        "files": {rel: sha256(files[rel]) for rel in sorted(files)},
    }
    MANIFEST.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"копия: тег {tag} ({commit[:7]}), файлов {len(files)}; manifest.json записан")
    if lock_problems():
        print("requirements.txt и requirements.lock расходятся — sync.sh --lock")
    snap_examples()


def requirement_lines(text: str) -> list:
    """Строки требований без комментариев, с продолжениями «\\»."""
    lines, cur = [], ""
    for raw in text.splitlines():
        line = re.sub(r"(^|\s)#.*$", "", raw).rstrip()
        if line.endswith("\\"):
            cur += line[:-1] + " "
            continue
        cur += line
        if cur.strip():
            lines.append(cur.strip())
        cur = ""
    return lines


def pin_of(line: str):
    """«имя==версия ; маркер» → (имя по PEP 503, версия, маркер), хэши строки."""
    hashes = re.findall(r"--hash=sha256:([0-9a-f]{64})\b", line)
    spec = re.sub(r"\s--hash=\S+", "", " " + line).strip()
    spec, _, marker = spec.partition(";")
    m = re.fullmatch(r"([A-Za-z0-9][A-Za-z0-9._-]*)==([^\s;]+)", spec.strip())
    if not m:
        return None, hashes
    name = re.sub(r"[-_.]+", "-", m.group(1)).lower()
    return (name, m.group(2), " ".join(marker.replace("'", '"').split())), hashes


def lock_problems() -> list:
    problems = []
    if not LOCK.is_file():
        return ["нет requirements.lock — sync.sh --lock"]
    want = []
    for line in requirement_lines(REQUIREMENTS.read_text(encoding="utf-8")):
        pin, _ = pin_of(line)
        if pin is None:
            problems.append(f"requirements.txt: строка не «имя==версия»: {line}")
        else:
            want.append(pin)
    got = []
    for line in requirement_lines(LOCK.read_text(encoding="utf-8")):
        pin, hashes = pin_of(line)
        if pin is None:
            problems.append(f"requirements.lock: строка не «имя==версия»: {line[:80]}")
            continue
        if not hashes:
            problems.append(f"requirements.lock: у {pin[0]}=={pin[1]} нет --hash=sha256")
        got.append(pin)
    def show(pin):
        return f"{pin[0]}=={pin[1]}" + (f" ; {pin[2]}" if pin[2] else "")

    for pin in sorted(set(want) - set(got)):
        problems.append(f"requirements.lock: нет {show(pin)}")
    for pin in sorted(set(got) - set(want)):
        problems.append(f"requirements.lock: {show(pin)} — нет в requirements.txt")
    return problems


WHEEL = re.compile(r"^(?P<dist>[^-]+)-(?P<ver>[^-]+)(-\d[^-]*)?-(?P<py>[^-]+)-(?P<abi>[^-]+)-(?P<plat>[^-]+)\.whl$")


def wheel_fits(filename: str) -> bool:
    """Колесо для образа: чистое или CPython 3.13 (cp313, abi3 до 3.13) под glibc manylinux x86_64 и aarch64."""
    m = WHEEL.match(filename)
    if not m:
        return False
    py, abi, plats = m.group("py").split("."), m.group("abi").split("."), m.group("plat").split(".")
    if "any" in plats and "none" in abi and any(p in ("py3", "py2", "py313", "cp313") for p in py):
        return True
    glibc = [p for p in plats if re.fullmatch(r"manylinux(1|2010|2014|_\d+_\d+)_(" + "|".join(WHEEL_ARCHES) + ")", p)]
    if not glibc:
        return False
    if "cp313" in abi and "cp313" in py:
        return True
    return "abi3" in abi and any(re.fullmatch(r"cp3(\d+)", p) and int(p[3:]) <= 13 for p in py)


def lock():
    blocks = []
    for line in requirement_lines(REQUIREMENTS.read_text(encoding="utf-8")):
        pin, _ = pin_of(line)
        if pin is None:
            die(f"requirements.txt: строка не «имя==версия»: {line}")
        spec = line.split(";")[0].strip()
        name, version = spec.split("==")
        url = f"https://pypi.org/pypi/{name}/{version}/json"
        try:
            with urllib.request.urlopen(url, timeout=30) as r:
                release = json.load(r)
        except OSError as e:
            die(f"PyPI {name}=={version}: {e}")
        wheels = sorted((u["filename"], u["digests"]["sha256"]) for u in release.get("urls", [])
                        if u.get("packagetype") == "bdist_wheel" and wheel_fits(u["filename"]))
        if not wheels:
            die(f"PyPI {name}=={version}: нет колёс cp313 manylinux {'/'.join(WHEEL_ARCHES)} и чистых")
        block = [f"# {f}" for f, _ in wheels]
        block.append(line + " \\")
        block += [f"    --hash=sha256:{h} \\" for _, h in wheels]
        block[-1] = block[-1][:-2]
        blocks.append("\n".join(block))
    head = ("# Замок пакетов утилиты слоя: requirements.txt утилиты с хэшами колёс PyPI — CPython 3.13,\n"
            "# glibc manylinux x86_64 и aarch64, и чистые колёса. Пишет sync.sh --lock, руками не правят.\n")
    LOCK.write_text(head + "\n" + "\n\n".join(blocks) + "\n", encoding="utf-8")
    print(f"requirements.lock: пакетов {len(blocks)}")


def check(clone=None):
    problems = []
    try:
        manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
        tag, commit, listed, formats = manifest["tag"], manifest["commit"], manifest["files"], manifest["formats"]
    except (OSError, ValueError, KeyError, TypeError) as e:
        die(f"manifest.json не читается: {e}")
    files = copy_files()
    for rel in sorted(rel for rel, data in files.items() if data is None):
        problems.append(f"{rel}: ссылка, байткод или __pycache__ — в копии утилиты их быть не должно")
    files = {rel: data for rel, data in files.items() if data is not None}
    for rel in sorted(set(listed) - set(files)):
        problems.append(f"{rel}: есть в manifest.json, нет в копии")
    for rel in sorted(set(files) - set(listed)):
        problems.append(f"{rel}: нет в manifest.json — файл не из тега {tag}")
    for rel in sorted(set(files) & set(listed)):
        if sha256(files[rel]) != listed[rel]:
            problems.append(f"{rel}: sha256 не тот, что в manifest.json — файл правили руками")
    for key, rel in FORMATS.items():
        f = formats.get(key) or {}
        data = files.get(rel, b"")
        if schema_version(data, key) != f.get("version"):
            problems.append(f"{rel}: номер формата {key} не тот, что в manifest.json")
        if (f.get("sha256") or {}).get(tag) != sha256(data):
            problems.append(f"{rel}: отпечаток тега {tag} в manifest.json не совпадает со схемой копии")
    problems += lock_problems()
    for dst, src in fixture_files().items():
        p = FIXTURE / dst
        if not p.is_file() or p.read_bytes() != files.get(src):
            problems.append(f"{p.relative_to(REPO)}: не как {src} копии — sync.sh <клон шаблона> <тег>")
    if clone is not None:
        got = git(clone, "rev-parse", "--verify", f"{tag}^{{commit}}").decode().strip()
        if got != commit:
            problems.append(f"тег {tag} в {clone} — коммит {got[:7]}, в manifest.json — {commit[:7]}: тег перевешен")
        theirs = tag_files(clone, tag)
        for rel in sorted(set(theirs) | set(files)):
            if theirs.get(rel) != files.get(rel):
                problems.append(f"{rel}: не как в теге {tag} шаблона")
    if problems:
        for p in problems:
            print(f"  {p}")
        print(f"FAIL: копия утилиты слоя — расхождений {len(problems)}")
        sys.exit(1)
    print(f"OK: копия утилиты слоя = manifest.json (тег {tag}, файлов {len(files)}), замок = requirements.txt"
          + (", файлы = тегу шаблона" if clone is not None else ""))


if ARGS[:1] == ["--check"] and len(ARGS) <= 2:
    check(ARGS[1] if len(ARGS) == 2 else None)
elif ARGS == ["--lock"]:
    lock()
elif len(ARGS) == 2 and not ARGS[0].startswith("-"):
    sync(*ARGS)
else:
    die("использование: sync.sh <клон шаблона> <тег> | sync.sh --lock | sync.sh --check [<клон шаблона>]")
PY
