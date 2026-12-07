#!/usr/bin/env python3
"""context.py — общая часть утилит слоёв методов (xpm.py, hm.py, swot.py, sim.py): схема и проверка файлов общего
контекста методов — комментариев, журнала правок, меток и находок аудита рядом с файлом карты или разбора
(.claude/rules/method-layers.md §4, «Общий контекст»). Утилита метода зовёт проверку из своего check, показывает коды
CTX-… в своём rules и снимает свои предупреждения и подсказки, решённые человеком в файле находок; аудиты методов
сливают здесь находки прогона с файлом находок. Это не скилл: у папки нет SKILL.md.

Схема — ../schemas/context.schema.json. Запуск — Python с PyYAML и jsonschema (окружение любой утилиты метода) и
всегда с -I: файлы — данные, а не код.
  ~/.cache/xpm-deep-dive/venv/bin/python -I .claude/skills/method-context/scripts/context.py <команда> …

  check ПУТЬ… [--index ФАЙЛ] [--repo ПАПКА] [--json]
                                         файлы общего контекста: ПУТЬ — файл слоя, файл общего контекста или папка
                                         (с вложенными папками)
  merge ФАЙЛ --run RUN.json [--map АДРЕС] [--index ФАЙЛ] [--repo ПАПКА] [--write]
                                         слить находки прогона аудита с файлом находок ФАЙЛ: печатает новый YAML,
                                         --write пишет его, а файл без записей удаляет
  rules [--json]                         реестр правил CTX-…: код, тяжесть, закрывают ли находку решением, что
                                         проверяет, пункт канона
  selftest, --selftest                   фикстуры scripts/fixtures/ и сверка списков модуля со схемой

Индекс слоя — адрес карты, её статус и элементы с полями первого уровня, статусом и записью-владельцем — даёт утилита
метода (--index — файл JSON или YAML с индексом по папкам, как у sim.py index --json: ключ папки — её путь от корня
репозитория: --repo, иначе репозиторий, где лежит модуль; индекс по файлам карт и одной карты папку не называет — из
файла он не годится). Без него проверка знает то, что выводится без слоя: код метода — ключ версии в корне файла слоя,
записи, на которые карта ссылается, — значения ref в файле слоя, номера правок — из файла правок. Тогда не сверяются
имя карты в map, есть ли элемент своего метода и его поле, статусы закрытия (CTX-K04).

Коды выхода: 0 — без ошибок (предупреждения не мешают); 1 — есть находки error, самопроверка нашла расхождения;
2 — ошибка вызова или окружения (нет файла, нет PyYAML и jsonschema, находки прогона не по форме, повтор или
незнакомый ключ в индексе, индекс из файла не по папкам) или отказ слияния: ошибки в файле находок, прогоне или
индексе, индекс не этой карты, файл слоя рядом не годится, файл другой карты — файл находок не тронут.
"""
import argparse
import contextlib
import copy
import dataclasses
import datetime
import io
import json
import os
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import threading
import time
from collections import Counter
from collections.abc import Mapping
from dataclasses import asdict, dataclass
from pathlib import Path

HERE = Path(__file__).resolve().parent
HOME = HERE.parent
REPO = HOME.parents[2]
SCHEMA = HOME / "schemas" / "context.schema.json"
FIXTURES = HERE / "fixtures"
VENVS = (
    *(Path(os.environ[v]).expanduser() / "venv" / "bin" / "python"
      for v in ("METHOD_HOME", "XPM_HOME", "HM_HOME", "SWOT_HOME", "INTERFACE_HOME", "DDD_HOME")
      if os.environ.get(v)),
    *(Path.home() / ".cache" / name / "venv" / "bin" / "python"
      for name in ("method-context", "xpm-deep-dive", "hypothesis-map-deep-dive", "swot-deep-dive",
                   "interface-deep-dive", "design-deep-dive")),
)
EXIT_OK, EXIT_FINDINGS, EXIT_USAGE = 0, 1, 2


def _venv_ready(py: Path) -> bool:
    return py.is_file() and os.access(py, os.X_OK) and subprocess.run(
        [str(py), "-I", "-c", "import yaml, jsonschema"],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    ).returncode == 0


def _reexec():
    """Без PyYAML и jsonschema — перезапуск в общем Python окружения утилит (с -I), если оно есть."""
    try:
        import jsonschema  # noqa: F401
        import yaml  # noqa: F401
        return
    except ImportError:
        pass
    if os.environ.get("CONTEXT_NOVENV") != "1":
        seen = set()
        for py in VENVS:
            key = str(py)
            if key in seen:
                continue
            seen.add(key)
            if _venv_ready(py):
                os.environ["CONTEXT_NOVENV"] = "1"
                os.execv(str(py), [str(py), "-I", str(Path(__file__).resolve()), *sys.argv[1:]])
    sys.stderr.write("context.py: нет PyYAML и jsonschema — поставьте окружение утилиты метода (например, "
                     ".claude/skills/xpm-deep-dive/scripts/install.sh)\n")
    sys.exit(EXIT_USAGE)


if __name__ == "__main__":
    _reexec()
import yaml  # noqa: E402
from jsonschema import Draft202012Validator  # noqa: E402


class UsageError(Exception):
    """Ошибка вызова или окружения — код выхода 2."""


class MergeError(ValueError):
    """Слияние не идёт, файл находок не тронут: прогон, его границы или индекс с ошибкой, индекс не этой карты, файл
    находок с ошибками или другой карты, файл слоя рядом не годится, решение у элемента общего ряда, чью карту индекс не
    называет, запись не удалась. Что не так — строками в problems."""

    def __init__(self, problems):
        self.problems = list(problems)
        super().__init__("; ".join(self.problems))


# ------------------------------------------------------------------ правила

@dataclass(frozen=True)
class Rule:
    severity: str      # error · warning — тяжесть находки
    checks: str        # что проверяет — строка реестра для rules утилиты метода
    canon: str         # пункт канона, на котором правило стоит
    act: bool = True   # находку решением не закрывают; у CTX-… так у всех: check решений не читает, а утилита
    #                    добавляет его находки после apply_decisions


RULES = {
    "CTX-SCHEMA": Rule("error", "файл читается как YAML, ключи в его словарях не повторяются и нет слияния <<; он "
                                "проходит схему context.schema.json: в корне context: 1, адрес map и один список "
                                "своего вида, записи — по форме канона, at — настоящая дата",
                       "§4 «Общий контекст»: записи и поля"),
    "CTX-F01": Rule("error", "файл лежит рядом с файлом карты или разбора — имя её файла с суффиксом вида; записи "
                             "дополнения слоя (ia.yaml) и подготовки идут в файлы карты", "§4 «Выгрузка»"),
    "CTX-F02": Rule("error", "список в корне — того вида, что суффикс имени файла", "§4 «Выгрузка»"),
    "CTX-F03": Rule("warning", "в файле есть записи: файла нет, пока ему нечего держать", "§4 «Выгрузка»"),
    "CTX-F04": Rule("error", "файл слоя рядом читается и строго, как перед слиянием: без повтора ключа, цикла и бомбы "
                             "псевдонимов, меток конфликта git; иначе элементов карты по нему не понять — записи об "
                             "элементах не сверяются, слияние находок отказывает; файл слоя, который не читается "
                             "вовсе, называет утилита слоя", "§4 «Элемент», «Находка аудита»"),
    "CTX-M01": Rule("error", "map — адрес этой карты или разбора; без индекса утилиты — адрес метода её файла",
                    "§4 «Выгрузка», «Элемент»"),
    "CTX-M02": Rule("error", "переданный индекс утилиты годится этой карте: не пуст, в записи карты — её адрес map и, "
                             "если есть, непустой elements, метод — тот же, что ключ версии файла слоя; в индексе по "
                             "папкам её папка названа путём от корня репозитория, точно, в папке — её файл; не подошёл "
                             "— проверка идёт без индекса и называет это находкой, а не молча", "§1 «Проверки»"),
    "CTX-R01": Rule("warning", "ref — элемент этой карты: сущность, карта, подготовка или запись дополнения по "
                               "индексу слоя либо запись другого слоя или метода, на которую карта ссылается; у "
                               "открытой ветки и метки — и запись соседней карты того же метода, у находки и решения — "
                               "нет: их место в файлах той карты, её называет индекс папки или сам адрес, и без "
                               "индекса тоже; у правки — элемент самой карты или подготовки, а исчезнувший добавлен "
                               "или удалён в журнале",
                    "§4 «Элемент», «Комментарий», «Правка», «Метка», «Находка аудита»"),
    "CTX-R02": Rule("warning", "field — поле первого уровня элемента по схеме слоя", "§4 «Элемент»"),
    "CTX-C01": Rule("error", "номера веток растут по порядку файла и не повторяются; записи ветки — по порядку "
                             "времени", "§4 «Комментарий», «Выгрузка»"),
    "CTX-N01": Rule("error", "номера правок — 1, 2, 3… по порядку файла, без пропусков и повторов",
                    "§4 «Правка», «Выгрузка»"),
    "CTX-N02": Rule("error", "статус правки — по автору и действию: у правки агента он есть, кроме переноса pull; "
                             "правка человека допущением не бывает; перенос — без статуса; разбирает правку только "
                             "человек — confirm, reject и decided от человека", "§4 «Правка», «Выгрузка»"),
    "CTX-N03": Rule("warning", "элемент неразобранной правки (допущение, столкновение) меняет только её разбор — и у "
                               "разобранной, пока её не разобрали (до decided.n): другая запись в нём — столкновение, "
                               "правка агента дописывается в неразобранную; элемент без field — сущность целиком и "
                               "пересекается с любым её полем; правку с decided не проверяют — её уже видел "
                               "человек, а журнал после разбора не правят", "§4 «Правка», «Элемент»"),
    "CTX-N04": Rule("error", "разбор правки: decided.n — правка confirm или reject этого журнала, сделанная позже; "
                             "confirm — у подтверждённой, reject — у отклонённой; by — автор разбора", "§4 «Правка»"),
    "CTX-N05": Rule("warning", "формулировки правки агента приходят допущением: в after правки агента, кроме переноса "
                               "pull, нет новой формулировки «подтверждено» — в claim и значениях claims по всему "
                               "значению, у изменения — там, где в before на том же пути её не было; подтверждает их "
                               "разбор человека", "§4 «Правка», §3"),
    "CTX-K01": Rule("error", "на элементе одна метка вида", "§4 «Метка»"),
    "CTX-K02": Rule("error", "from метки — номер правки журнала", "§4 «Метка»"),
    "CTX-K03": Rule("warning", "метка по каскаду согласована со своей правкой: by — автор правки; отклонили правку — "
                               "её меток нет; перенос pull каскадных меток не ставит", "§4 «Метка», «Выгрузка»"),
    "CTX-K04": Rule("error", "открытая метка не даёт закрыть (stable) карту или разбор, а у слоя со статусом записи — "
                             "и её элемент", "§4 «Метка»"),
    "CTX-A01": Rule("error", "ключ находки code + ref + field не повторяется", "§4 «Находка аудита»"),
    "CTX-A02": Rule("warning", "решение «принята» или «ложная» закрывает только суждение — предупреждение или "
                               "подсказку утилиты, где проверка могла ошибиться или так задумано; не снимает ошибку "
                               "утилиты и находку с кодом, который решением не закрывают (act в реестре утилиты): не "
                               "выполнено условие закрытия или требование канона, формулировка ждёт подтверждения, "
                               "читаемый вид устарел, срок прошёл, замер вышел за границу, ключ находки один на "
                               "несколько случаев", "§1 «Проверки», §4 «Находка аудита»"),
    "CTX-A03": Rule("warning", "решение по машинной находке — утилиты слоя этой карты: audit — <код карты>.py",
                    "§4 «Находка аудита»"),
}
SEV_ORDER = {"error": 0, "warning": 1}
SEV_WORD = {"error": "ошибка", "warning": "предупреждение", "info": "подсказка", "hint": "подсказка"}
# ↑ тяжесть утилиты словом записи находки: третий уровень у xpm.py, hm.py и swot.py — info, у sim.py — hint

# ------------------------------------------------------------------ слова канона

KINDS = ("comments", "changes", "marks", "findings")          # вид файла: суффикс имени и список в корне
KIND_ORDER = {k: i for i, k in enumerate(KINDS)}
KIND_WORD = {"comments": "комментарии", "changes": "журнал правок", "marks": "метки", "findings": "находки аудита"}
SUPPLEMENTS = ("ia",)          # ключи дополнений слоя (§1): их записи идут в файлы основной карты
WHOLE = ("map", "prep")        # виды, чей адрес называет карту целиком, без id: сама карта и её подготовка
SHARED = {"sim": ("story", "realization")}      # общий ряд карт поверхности (§1): история и её форма, в их адресе нет
#                                                 имени второй карты
NOT_CODES = SUPPLEMENTS + ("context",)                        # целые ключи в корне, которые не код метода
AGENT = "агент"
COMMENT_STATE = ("открыт", "решён")
CHANGE_OP = ("добавление", "изменение", "удаление", "перестановка")
CHANGE_STATE = ("допущение", "столкновение", "подтверждено", "отклонено")
UNRESOLVED = ("допущение", "столкновение")
RESOLVED = ("подтверждено", "отклонено")
REVIEW = ("confirm", "reject")
PULL = "pull"
MARK_KIND = ("перепроверить",)
SEVERITY = ("ошибка", "предупреждение", "подсказка")
FINDING_STATE = ("открыта", "править", "принята", "ложная")
LIVE = ("открыта", "править")          # прогон их обновляет, а не найденные в границах убирает
SETTLED = ("принята", "ложная")        # прогон их не поднимает; уходят, когда элемента нет
DECIDED = ("править", "принята", "ложная")
AUDITS = ("xpm-audit", "hypothesis-map-audit", "swot-audit", "interface-audit", "cross-audit")
CHECK_LENS = "check"
FINDING_FIELDS = ("ref", "field", "audit", "lens", "code", "severity", "title", "risk", "suggestion", "evidence",
                  "at")
RECORD_ORDER = FINDING_FIELDS + ("state", "decided")
ENUMS = (   # (указатель в схеме, список модуля) — selftest сверяет их
    ("#/$defs/comment/properties/state/enum", COMMENT_STATE),
    ("#/$defs/change/properties/state/enum", CHANGE_STATE),
    ("#/$defs/changeItem/properties/op/enum", CHANGE_OP),
    ("#/$defs/mark/properties/kind/enum", MARK_KIND),
    ("#/$defs/finding/properties/severity/enum", SEVERITY),
    ("#/$defs/finding/properties/state/enum", FINDING_STATE),
    ("#/$defs/finding/properties/audit/anyOf/0/enum", AUDITS),
    ("#/$defs/finding/allOf/0/if/properties/state/enum", DECIDED),
    ("#/$defs/finding/allOf/1/if/properties/state/enum", SETTLED),
)
ADDRESS = re.compile(r"^([a-z]+):([a-z][a-z0-9-]*)(?::(\S+))?$")       # та же форма, что address в схеме
MAP_ADDRESS = re.compile(r"^[a-z]+:map:\S+$")
CODE = re.compile(r"^[a-z]+$")
TOOL = re.compile(r"^[a-z]+\.py$")                      # утилита слоя <код>.py в audit решения по машинной находке
AT = re.compile(r"^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9]"
                r"(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$")


# ------------------------------------------------------------------ данные

def as_list(x):
    return x if isinstance(x, list) else []


def as_dict(x):
    return x if isinstance(x, dict) else {}


def sstr(x):
    """Непустая строка или None."""
    return x if isinstance(x, str) and x.strip() else None


def num(x):
    """Целое (не да/нет) или None."""
    return x if isinstance(x, int) and not isinstance(x, bool) else None


def code_of(address):
    m = ADDRESS.match(address) if isinstance(address, str) else None
    return m.group(1) if m else None


def parse_at(x):
    """Дата и время записи — datetime с поясом; не по форме — None (форму называет схема)."""
    if not isinstance(x, str) or not AT.match(x):
        return None
    try:
        t = datetime.datetime.fromisoformat(x.replace("Z", "+00:00"))
    except ValueError:
        return None
    return t if t.tzinfo else None


def el(ref, field=None) -> str:
    """Элемент словами: «адрес», поле."""
    return f"«{ref}»" + (f", поле {field}" if field else "")


def overlap(a, b) -> bool:
    """Элементы (ref, field) сводятся: тот же ref и то же поле, или одна из записей — без field, о сущности целиком."""
    return a[0] == b[0] and (a[1] is None or b[1] is None or a[1] == b[1])


def claim_states(value, field=None) -> dict:
    """{путь: state} статусов формулировок в значении поля или сущности: каждый claim и значения claims; у поля claim
    значение — сам статус, у claims — словарь статусов. Путь — ключи словарей, у элемента списка — его id, у связи —
    ref и род (rel), иначе номер: перестановка и вставка в списке путь не сдвигают."""
    out = {}

    def key(v, i):
        if isinstance(v, dict) and v.get("id") is not None and not isinstance(v.get("id"), (dict, list)):
            return f"id={v['id']}"
        if isinstance(v, dict) and sstr(v.get("ref")):
            return f"ref={v['ref']}" + (f",rel={v['rel']}" if sstr(v.get("rel")) else "")
        return str(i)

    def walk(x, path):
        if isinstance(x, dict):
            for k, v in x.items():
                if k == "claim" and isinstance(v, dict):
                    out[path + ("claim",)] = v.get("state")
                elif k == "claims" and isinstance(v, dict):
                    out.update({path + ("claims", str(kk)): vv.get("state") for kk, vv in v.items()
                                if isinstance(vv, dict)})
                else:
                    walk(v, path + (str(k),))
        elif isinstance(x, list):
            for i, v in enumerate(x):
                walk(v, path + (key(v, i),))

    if field == "claim" and isinstance(value, dict):
        out[()] = value.get("state")
    elif field == "claims" and isinstance(value, dict):
        out.update({(str(k),): v.get("state") for k, v in value.items() if isinstance(v, dict)})
    else:
        walk(value, ())
    return out


UNBUILT = (TypeError, KeyError, AttributeError, IndexError, OverflowError)   # значение с тегом !!, которое не строится


def read_yaml(path: Path, parse=yaml.safe_load):
    """→ (данные, None) или (None, что не так словами). Файл слоя модуль читает так — как он есть. Значение, которое не
    строится (дата без кавычек вне календаря, !!int ''), и вложенность глубже стека — ошибка чтения, а не падение."""
    try:
        text = path.read_text(encoding="utf-8")
    except UnicodeDecodeError:
        return None, "не в UTF-8 — пересохраните файл в UTF-8"
    except OSError as e:
        return None, f"не читается: {e.strerror or e}"
    try:
        return parse(text), None
    except ValueError as e:
        return None, f"не читается как YAML: дата или число без кавычек — {e}"
    except UNBUILT as e:
        return None, f"не читается как YAML: значение с тегом !! не строится ({type(e).__name__})"
    except RecursionError:
        return None, "не читается как YAML: вложенность глубже, чем можно разобрать"
    except yaml.YAMLError as e:
        mark = getattr(e, "problem_mark", None)
        where = f" (строка {mark.line + 1}, столбец {mark.column + 1})" if mark is not None else ""
        problem = getattr(e, "problem", None) or str(e).splitlines()[0]
        return None, f"не читается как YAML{where}: {problem}"


YAML_TAG = "tag:yaml.org,2002:"
REPEAT_FIX = "оставьте один ключ и перенесите в него нужное из остальных"
REPEAT = f"прочитается только последний, остальные молча потеряются: {REPEAT_FIX}"          # слой, подготовка и прочее
REPEAT_DECISION = ("прочитается только последний, остальные молча потеряются, и с ними может потеряться решение "
                   f"человека: {REPEAT_FIX}")                              # файлы общего контекста, прогон и индекс


def key_errors(loader, root, merge=False) -> list:
    """Ошибки ключей в словарях документа на любом уровне — строками «путь: что не так — чем грозит: как исправить» по
    порядку файла. Повтор ключа: ключи равны, когда равны их значения (a и "a", 1 и 0x1), и PyYAML молча берёт
    последнее; одинаковые ключи разных словарей — не повтор. YAML-слияние << (кроме merge): YAML 1.2 его не знает, и
    часть программ прочитает запись без его полей, а перекрытие через << — та же молчаливая замена. Узел под псевдонимом
    (*имя) проходится один раз, поэтому и цикл псевдонимов обход не зациклит."""
    out, stack, seen = [], [(root, ())], set()
    while stack:
        node, path = stack.pop()
        if id(node) in seen:
            continue
        seen.add(id(node))
        if isinstance(node, yaml.SequenceNode):
            stack += [(x, (*path, i)) for i, x in enumerate(node.value)]
        if not isinstance(node, yaml.MappingNode):
            continue
        keys = {}                                         # значение ключа → [(строка файла, ключ как в файле)]
        for key, value in node.value:
            line = key.start_mark.line + 1
            stack.append((value, (*path, str(key.value) if isinstance(key, yaml.ScalarNode) else "?")))
            if key.tag == YAML_TAG + "merge":
                if not merge:
                    out.append((line, f"{fmt_path(path)}: YAML-слияние «<<» (строка {line}) — часть программ его не "
                                      "подставляет и прочитает запись без его полей: впишите эти поля прямо"))
            elif isinstance(key, yaml.ScalarNode):        # составной ключ PyYAML не разбирает: файл не прочитается
                same = key.value if key.tag in (YAML_TAG + "str", YAML_TAG + "value") else loader.construct_object(key)
                keys.setdefault(same, []).append((line, key.value))
        for at in (x for x in keys.values() if len(x) > 1):
            names = " = ".join(f"«{x}»" for x in dict.fromkeys(name for _, name in at))
            lines = [str(x) for x in dict.fromkeys(line for line, _ in at)]
            where = f"строка {lines[0]}" if len(lines) == 1 else f"строки {', '.join(lines[:-1])} и {lines[-1]}"
            out.append((at[0][0], f"{fmt_path(path)}: ключ {names} повторяется ({where}) — "
                                  f"{REPEAT if merge else REPEAT_DECISION}"))
    return [text for _, text in sorted(out)]


SWELL = 10                     # во сколько раз псевдонимы могут развернуть документ, сверх запаса ниже
SWELL_SPARE = 100_000          # узлов запаса: решения и записи иногда делят значение псевдонимом


def swell_problem(root, kids) -> str | None:
    """Цикл или раздувание псевдонимами в графе узлов root: kids(узел) → дочерние узлы. Псевдоним (*имя) ведёт на тот
    же узел, поэтому обход по графу короткий, а развёрнутый документ — бомба псевдонимов — может быть огромным, и
    проверка схемы с календарём at прошли бы его целиком. → что не так словами или None. Обход без рекурсии."""
    nodes, stack = set(), [root]
    while stack:                                          # сколько узлов на самом деле
        n = stack.pop()
        if id(n) not in nodes:
            nodes.add(id(n))
            stack.extend(kids(n))
    limit = SWELL * len(nodes) + SWELL_SPARE
    size, state, stack = {}, {}, [(root, False)]          # state: 1 — на пути обхода, 2 — посчитан
    while stack:
        n, done = stack.pop()
        if done:
            size[id(n)] = 1 + sum(size[id(k)] for k in kids(n))
            state[id(n)] = 2
            if size[id(n)] > limit:
                return (f"псевдонимы (&имя, *имя) разворачивают документ из {len(nodes)} узлов больше чем в {limit} — "
                        "по такому файлу проверка и слияние зависли бы: впишите значения прямо")
            continue
        if state.get(id(n)) == 2:
            continue
        if state.get(id(n)) == 1:
            return "цикл псевдонимов — значение ссылается само на себя: впишите значения прямо"
        state[id(n)] = 1
        stack.append((n, True))
        for k in kids(n):
            if state.get(id(k)) == 1:
                return "цикл псевдонимов — значение ссылается само на себя: впишите значения прямо"
            if state.get(id(k)) != 2:
                stack.append((k, False))
    return None


def node_kids(n) -> list:
    if isinstance(n, yaml.MappingNode):
        return [x for pair in n.value for x in pair]
    return list(n.value) if isinstance(n, yaml.SequenceNode) else []


def data_kids(x) -> list:
    if isinstance(x, dict):
        return [*x.keys(), *x.values()]
    return list(x) if isinstance(x, (list, tuple)) else []


def parse_yaml(text, merge=False):
    """safe_load со сверкой ключей и псевдонимов: → (данные, []) или (None, ошибки строками) — повтор ключа на любом
    уровне, цикл и бомба псевдонимов; merge — << разрешено. Что не читается вовсе — синтаксис, значение, которое не
    строится, вложенность глубже стека, — YAMLError; пустой текст — (None, []). Так утилиты строго читают свои файлы
    (README, «Строгое чтение своих файлов»): сигнатура и результат — часть договора с ними."""
    loader = yaml.SafeLoader(text)                        # те же шаги, что у safe_load, между ними — сверка ключей
    try:
        root = loader.get_single_node()
        if root is None:
            return None, []
        errors = key_errors(loader, root, merge)
        swell = swell_problem(root, node_kids)
        errors += [f"(корень): {swell}"] if swell else []
        return (None if errors else loader.construct_document(root)), errors
    except ValueError as e:                               # дата без кавычек, которой нет в календаре
        raise yaml.YAMLError(f"дата или число без кавычек — {e}") from e
    except UNBUILT as e:
        raise yaml.YAMLError(f"значение с тегом !! не строится ({type(e).__name__})") from e
    except RecursionError as e:
        raise yaml.YAMLError("вложенность глубже, чем можно разобрать") from e
    finally:
        loader.dispose()


class Pairs(list):
    """Объект JSON парами по порядку файла: по ним виден повтор ключа."""


def parse_json(text):
    """json.loads со сверкой ключей на любом уровне: → (данные, []) или (None, ошибки ключей строками «путь: ключ «…»
    повторяется — …» по порядку файла): json.loads, как и PyYAML, молча берёт последнее значение. Одинаковые ключи
    разных объектов — не повтор. Не JSON — ValueError."""
    repeated = []

    def obj(pairs):
        d = dict(pairs)
        if len(d) < len(pairs):
            repeated.append(pairs)
        return d

    data = json.loads(text, object_pairs_hook=obj)
    if not repeated:
        return data, []
    errors, stack = [], [(json.loads(text, object_pairs_hook=Pairs), ())]       # пути — вторым проходом по парам
    while stack:
        x, path = stack.pop()
        if isinstance(x, Pairs):
            errors += [f"{fmt_path(path)}: ключ «{k}» повторяется — {REPEAT_DECISION}"
                       for k, n in Counter(k for k, _ in x).items() if n > 1]
        if isinstance(x, list):
            inner = x if isinstance(x, Pairs) else enumerate(x)
            stack += reversed([(v, (*path, k)) for k, v in inner])
    return None, errors


def load_context(path: Path):
    """Строгое чтение файла общего контекста: → (данные, None, []); не читается — (None, что не так словами, []);
    повтор ключа или << — (None, None, ошибки ключей строками): каким записям такого файла верить, неизвестно."""
    keys = []

    def parse(text):
        data, errors = parse_yaml(text)
        keys.extend(errors)
        return data

    data, err = read_yaml(path, parse)
    return data, err, [] if err else keys


def load_yaml(path: Path):
    """→ (данные, None) или (None, что не так словами). Файл общего контекста — его узнают по имени — читается строго,
    как у load_context; прочие — как есть."""
    if not is_context_file(path):
        return read_yaml(path)
    data, err, keys = load_context(path)
    return data, err or ("с ошибкой в ключах: " + "; ".join(keys) if keys else None)


def show(p) -> str:
    """Путь для сообщений: от текущей папки, иначе от корня репозитория, иначе как есть."""
    p = Path(p).resolve()
    for base in (Path.cwd(), REPO):
        try:
            return str(p.relative_to(base.resolve())) or "."
        except ValueError:
            continue
    return str(p)


def dump(doc) -> str:
    return yaml.safe_dump(doc, allow_unicode=True, sort_keys=False, width=120, default_flow_style=False)


# ------------------------------------------------------------------ файлы

def context_kind(name: str):
    """Вид файла общего контекста по суффиксу имени: comments · changes · marks · findings; иначе None."""
    for k in KINDS:
        tail = f".{k}.yaml"
        if name.endswith(tail) and len(name) > len(tail):
            return k
    return None


def is_context_file(path) -> bool:
    """Файл общего контекста по имени — утилите, чтобы не принять его за карту (story-map.<имя>.yaml)."""
    return context_kind(Path(path).name) is not None


def layer_name(name: str, kind: str) -> str:
    """Имя файла слоя по имени файла общего контекста: map.comments.yaml → map.yaml."""
    return name[: -len(f".{kind}.yaml")] + ".yaml"


def context_paths(layer) -> dict:
    """Пути четырёх файлов общего контекста рядом с файлом слоя — есть они или нет: {вид: путь}."""
    layer = Path(layer)
    stem = layer.name[:-5] if layer.name.endswith(".yaml") else layer.name
    return {k: layer.parent / f"{stem}.{k}.yaml" for k in KINDS}


def version_key(data):
    """Код метода — ключ версии формата в корне файла карты или разбора (§1): латиница с целым значением."""
    for k, v in as_dict(data).items():
        if isinstance(k, str) and CODE.match(k) and k not in NOT_CODES and num(v) is not None:
            return k
    return None


def layer_problem(layer: Path):
    """Почему рядом с этим файлом не бывает файлов общего контекста; None — это карта или разбор, либо файл слоя не
    читается (его находки даёт утилита слоя)."""
    if not layer.is_file():
        return (f"рядом нет файла «{layer.name}» — файл общего контекста лежит рядом с файлом своей карты или разбора, "
                "имя — её файла с суффиксом вида; без карты записи никому не принадлежат: перенесите файл к карте или "
                "удалите его вместе с картой")
    data, err = read_yaml(layer)
    if err or not isinstance(data, dict) or version_key(data):
        return None
    sup = next((k for k in SUPPLEMENTS if num(data.get(k)) is not None), None)
    if sup:
        return (f"«{layer.name}» — дополнение слоя (ключ {sup}): его записи идут в файлы основной карты — перенесите "
                "записи туда")
    if any(isinstance(k, str) and k.endswith("-prep") and num(v) is not None for k, v in data.items()):
        return f"«{layer.name}» — подготовка к сессии: её правки и ветки идут в файлы её карты — перенесите записи туда"
    return (f"«{layer.name}» — не карта и не разбор: в его корне нет ключа версии с кодом метода — файлы общего "
            "контекста лежат только рядом с картой или разбором")


def refs_of(data) -> set:
    """Адреса, на которые ссылается файл слоя: значения ref во всём файле — поле refs у сущности и другие связи по
    форме §2."""
    out, seen, stack = set(), set(), [data]               # псевдоним — тот же объект: его проходим один раз
    while stack:
        x = stack.pop()
        if not isinstance(x, (dict, list)) or id(x) in seen:
            continue
        seen.add(id(x))
        if isinstance(x, dict):
            r = x.get("ref")
            if isinstance(r, str) and ADDRESS.match(r):
                out.add(r)
            stack.extend(x.values())
        else:
            stack.extend(x)
    return out


def folder_supplements(folder: Path) -> set:
    return {k for k in SUPPLEMENTS if (folder / f"{k}.yaml").is_file()}


# ------------------------------------------------------------------ схема

_SCHEMA = None
_VALIDATORS = {}


def read_schema(path: Path) -> dict:
    try:
        data, keys = parse_json(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as e:
        raise UsageError(f"схема {show(path)} не читается: {e}") from e
    if keys:
        raise UsageError(f"схема {show(path)} не читается: " + "; ".join(keys))
    return data


def schema() -> dict:
    global _SCHEMA
    if _SCHEMA is None:
        _SCHEMA = read_schema(SCHEMA)
        Draft202012Validator.check_schema(_SCHEMA)
    return _SCHEMA


def validator(defn=None):
    """Валидатор всего файла или одного определения схемы ($defs/<defn>)."""
    if defn not in _VALIDATORS:
        s = schema()
        sub = s if defn is None else {"$schema": s["$schema"], "$defs": s["$defs"], "$ref": f"#/$defs/{defn}"}
        _VALIDATORS[defn] = Draft202012Validator(sub)
    return _VALIDATORS[defn]


def schema_at(pointer: str):
    node = schema()
    for part in pointer.removeprefix("#/").split("/"):
        node = node[int(part)] if isinstance(node, list) else node[part]
    return node


def fmt_path(path) -> str:
    out = ""
    for p in path:
        out += f"[{p}]" if isinstance(p, int) else (f".{p}" if out else str(p))
    return out or "(корень)"


TYPE_WANT = {"string": "строка", "integer": "целое число", "number": "число", "boolean": "да/нет (true/false)",
             "array": "список", "object": "словарь", "null": "пусто"}
REQUIRED_HINT = {
    ("", "context"): "версия формата: context: 1",
    ("", "map"): "адрес карты или разбора, к которым относятся записи: <код>:map:<карта>",
    ("comments", "resolved"): "у решённой ветки — кто и когда её решил: resolved: {by, at}",
    ("changes", "decided"): "у разобранной правки — кто, когда и какой правкой её разобрал: decided: {by, at, n}",
    ("changes", "before"): "значение до правки есть у удаления, изменения и перестановки (у перестановки — id соседа "
                           "слева, пусто — первое место)",
    ("changes", "after"): "значение после правки есть у добавления, изменения и перестановки (у перестановки — id "
                          "соседа слева, пусто — первое место)",
    ("findings", "decided"): "у решения по находке — кто, когда и почему: decided: {by, at, why}",
    ("findings", "why"): "у «принята» и «ложная» пояснение обязательно: почему так задумано или в чём аудит ошибся",
    ("marks", "why"): "пояснение метки обязательно: что изменилось и что проверить",
}
NOT_HINT = {
    ("comments", "resolved"): "поле «resolved» — только у решённой ветки (state: решён): уберите его или решите ветку",
    ("changes", "decided"): "поле «decided» — только у разобранной правки (state: подтверждено или отклонено): уберите "
                            "его или поставьте статус разбора",
    ("changes", "before"): "у добавления — только after: значения до правки у новой сущности или поля нет — уберите "
                           "before",
    ("changes", "after"): "у удаления — только before: значения после правки у удалённого нет — уберите after",
    ("findings", "decided"): "поле «decided» — только у решения по находке (state: править, принята или ложная): "
                             "уберите его или поставьте решение",
}
ENUM_HINT = {
    DECIDED: "; машинная находка без решения в файл не идёт — она живёт в базе приложения",
    ("предупреждение", "подсказка"): "; ошибку утилиты решением не снимают",
}
MIN_ITEMS_HINT = {"posts": "первая запись ветки — вопрос, сомнение или поправка",
                  "items": "правка меняет хотя бы один элемент"}


def _type_word(x) -> str:
    if isinstance(x, bool):
        return "да/нет"
    if isinstance(x, (int, float)):
        return "число"
    if isinstance(x, str):
        return "строка"
    if isinstance(x, list):
        return "список"
    if isinstance(x, dict):
        return "словарь"
    return "пусто" if x is None else type(x).__name__


def _pattern_hint(pattern: str, inst) -> str:
    d = schema()["$defs"]
    if pattern == d["address"]["pattern"]:
        return (f"«{inst}» — не адрес: сущность карты — <код>:<вид>:<карта>/<id>, карта целиком — <код>:map:<карта>, "
                "запись слоя — <слой>:<вид>:<slug>")
    if pattern == d["mapAddress"]["pattern"]:
        return f"«{inst}» — не адрес карты: <код>:map:<карта>, например xpm:map:zapis-k-vrachu"
    if pattern == d["at"]["pattern"]:
        return f"«{inst}» — не дата и время: ГГГГ-ММ-ДДTчч:мм:сс с поясом (Z или +03:00), строкой в кавычках"
    if pattern == d["field"]["pattern"]:
        return f"«{inst}» — не ключ поля: поле элемента — ключ первого уровня схемы слоя латиницей (goal)"
    if pattern == d["token"]["pattern"]:
        return f"«{inst}» — с пробелом: код правила и имя луча — одним словом"
    if pattern == d["text"]["pattern"]:
        return "пустая строка — напишите текст или уберите поле"
    if pattern == d["change"]["properties"]["action"]["pattern"]:
        return f"«{inst}» — не slug действия: латиница, цифры и дефисы (move-below)"
    if pattern == TOOL.pattern:
        return (f"«{inst}» с лучом check: check — луч решения по машинной находке, а audit у него — утилита слоя "
                "<код>.py; у находки аудита — свой луч")
    return f"«{inst}» — не по форме: {pattern}"


def schema_message(e) -> str:
    v, inst, path = e.validator, e.instance, list(e.absolute_path)
    section = path[0] if path and isinstance(path[0], str) else ""
    last = path[-1] if path else None
    if v == "required":
        m = re.search(r"'(.+?)' is a required property", e.message)
        name = m.group(1) if m else "?"
        if (section, name, last) == ("changes", "n", "decided"):
            return ("нет обязательного поля «n» — номер правки confirm или reject, которой человек разобрал эту "
                    "правку: decided: {by, at, n}")
        return f"нет обязательного поля «{name}» — {REQUIRED_HINT.get((section, name), 'допишите его')}"
    if v == "additionalProperties":
        tail = e.message.split("(", 1)[1] if "(" in e.message else ""
        extra = ", ".join(f"«{x}»" for x in re.findall(r"'([^']+)'", tail))
        return (f"лишнее поле {extra} — в схеме такого нет, а своих полей приложение к записям не добавляет: опечатку "
                "исправьте по схеме, чужое поле уберите")
    if v == "enum":
        allowed = ", ".join(f"«{x}»" for x in e.validator_value)
        hint = ENUM_HINT.get(tuple(e.validator_value), "")
        if last == "severity" and inst in SEV_WORD:
            hint += f"; тяжесть утилиты пишется словом: {inst} — «{SEV_WORD[inst]}»"
        return f"значение {json.dumps(inst, ensure_ascii=False, default=str)} не из списка — возьмите одно из: " \
               f"{allowed}{hint}"
    if v == "const" and path == ["context"]:
        if num(inst) is not None and inst > e.validator_value:
            return f"формат {inst}, а модуль знает формат {e.validator_value} — обновите модуль из шаблона стратегии"
        return f"здесь должно быть context: {e.validator_value} — версия формата файлов общего контекста"
    if v == "const" and last == "lens":
        return "у решения по машинной находке луч — check: поставьте lens: check"
    if v == "const":
        return f"здесь должно быть {json.dumps(e.validator_value, ensure_ascii=False)}, а стоит " \
               f"{json.dumps(inst, ensure_ascii=False, default=str)}"
    if v == "type":
        want = e.validator_value
        if isinstance(inst, datetime.datetime):
            return (f"время {inst.isoformat()} без кавычек YAML читает своим типом, а нужна строка: возьмите в "
                    f"кавычки — \"{inst.isoformat()}\"")
        if isinstance(inst, datetime.date):
            return (f"дата {inst.isoformat()} без кавычек читается датой, а нужна строка с датой и временем в "
                    "кавычках")
        if want == ["string", "null"]:
            return "у перестановки before и after — id соседа слева строкой, пусто — первое место"
        if want == "string" and num(inst) is not None:
            return f"значение {inst} — число, а нужна строка: возьмите в кавычки — \"{inst}\""
        if want == "integer" and isinstance(inst, str) and inst.strip().isdigit():
            return f"номер «{inst}» — строка, а нужно целое число: уберите кавычки"
        words = " или ".join(TYPE_WANT.get(w, w) for w in (want if isinstance(want, list) else [want]))
        return f"здесь нужен тип «{words}», а стоит «{_type_word(inst)}»"
    if v == "minLength" and last in ("before", "after"):
        return "у перестановки id соседа слева — непустая строка, первое место — пусто (null)"
    if v == "minLength":
        return "пустая строка — напишите текст или уберите поле"
    if v == "minItems":
        hint = MIN_ITEMS_HINT.get(last, "")
        return "список пуст — нужна хотя бы одна запись" + (f": {hint}" if hint else "")
    if v == "minimum":
        return f"значение {inst} меньше {e.validator_value} — номера идут с {e.validator_value}"
    if v == "pattern":
        return _pattern_hint(e.validator_value, inst)
    if v == "oneOf" and not path:
        have = [k for k in KINDS if isinstance(inst, dict) and k in inst]
        if not have:
            return "в корне нет списка записей — нужен один список по виду файла: comments, changes, marks или findings"
        return (f"в корне несколько списков ({', '.join(have)}) — у файла один вид: оставьте список его вида, "
                "остальные записи — в файлы своего вида")
    if v == "anyOf" and last == "audit":
        return (f"«{inst}» — не аудит и не утилита слоя: скилл аудита ({', '.join(AUDITS)}) или утилита <код>.py у "
                "решения по машинной находке")
    if v == "not":
        req = as_list(as_dict(e.validator_value).get("required"))
        name = req[0] if req else "?"
        return NOT_HINT.get((section, name), f"поле «{name}» здесь лишнее — уберите его")
    return e.message


def bad_times(data, path=()):
    """→ [(путь, сообщение)]: at по форме, а такой даты или времени нет (тридцатое февраля) — схема держит форму,
    календарь сверяет datetime.fromisoformat. before и after правки — значения слоя: их не трогаем. Узел, на который
    ведут несколько псевдонимов, проходится один раз — по первому пути; обход без рекурсии."""
    out, seen, stack = [], set(), [(data, tuple(path))]
    while stack:
        x, at = stack.pop()
        if not isinstance(x, (dict, list)) or id(x) in seen:
            continue
        seen.add(id(x))
        if isinstance(x, list):
            stack.extend((v, (*at, i)) for i, v in reversed(list(enumerate(x))))
            continue
        for k, v in reversed(list(x.items())):
            if k == "at" and isinstance(v, str) and AT.match(v) and parse_at(v) is None:
                out.append(([*at, k], f"«{v}» — такой даты или времени нет: число месяца вне календаря — "
                                      "исправьте at"))
            elif k not in ("before", "after"):
                stack.append((v, (*at, k)))
    return sorted(out, key=lambda x: [str(p) for p in x[0]])


def schema_errors(data, defn=None):
    """→ [(путь, сообщение)] по схеме: весь файл или одно определение ($defs/<defn>); у at — ещё календарь."""
    errs = sorted(validator(defn).iter_errors(data), key=lambda e: [str(p) for p in e.absolute_path])
    out = [(list(e.absolute_path), schema_message(e)) for e in errs] + bad_times(data)
    return sorted(out, key=lambda x: [str(p) for p in x[0]])


# ------------------------------------------------------------------ индекс слоя

@dataclass
class Element:
    """Элемент индекса слоя. Нет статуса и владельца — элемент закрытию не мешает и сам не закрывается."""
    fields: frozenset = None      # поля первого уровня по схеме слоя; None — поля не сверяются
    status: str = None            # draft · stable — у записи со статусом закрытия
    owner: str = None             # адрес записи, закрытию которой элемент мешает


def as_element(v) -> Element:
    if isinstance(v, Element):
        return v
    if isinstance(v, dict):
        f = v.get("fields")
        return Element(frozenset(str(x) for x in f) if isinstance(f, (list, tuple, set, frozenset)) else None,
                       sstr(v.get("status")), sstr(v.get("owner")))
    if isinstance(v, (list, tuple, set, frozenset)):
        return Element(frozenset(str(x) for x in v))
    return Element()


@dataclass
class Index:
    """Индекс слоя одной карты или разбора — то, что утилита метода передаёт проверке."""
    map: str = None               # адрес карты: xpm:map:zapis-k-vrachu; None — имя карты утилите неизвестно
    status: str = None            # статус карты или разбора целиком: draft · stable
    elements: dict = None         # адрес элемента → Element; None — элементы не сверяются
    links: frozenset = None       # записи других слоёв и методов, на которые карта ссылается; None — из файла слоя
    code: str = None              # код метода; None — из map
    own: frozenset = None         # коды своих адресов; None — метод карты и коды элементов индекса

    def __post_init__(self):
        if self.elements is not None:
            self.elements = {str(k): as_element(v) for k, v in dict(self.elements).items()}
            if self.map and self.map not in self.elements:
                self.elements[self.map] = Element()
        if self.links is not None:
            self.links = frozenset(str(x) for x in self.links)
        if self.own is not None:
            self.own = frozenset(self.own)
        if self.code is None and self.map:
            self.code = code_of(self.map)

    @classmethod
    def of(cls, obj, layer=None):
        """Индекс из Index, из словаря одной карты {map, status, elements, links} или из вывода утилиты по файлам карт
        {<файл слоя>: {…}} (sim.py index --json) — по имени файла слоя layer."""
        if obj is None or isinstance(obj, Index):
            return obj
        d = as_dict(obj)
        if not {"map", "status", "elements", "links"} & set(d):
            v = d.get(layer) if layer else None
            if isinstance(v, Index) or v is None:
                return v
            d = as_dict(v)
        links = d.get("links")
        return cls(map=sstr(d.get("map")), status=sstr(d.get("status")),
                   elements=d.get("elements") if isinstance(d.get("elements"), dict) else None,
                   links=links if isinstance(links, (list, tuple, set, frozenset)) else None)

    def codes(self) -> frozenset:
        if self.own is not None:
            return self.own
        out = {self.code} if self.code else set()
        out |= {c for c in map(code_of, self.elements or ()) if c}
        return frozenset(out)


def derive_index(layer) -> Index:
    """Индекс, который выводится без слоя: код метода — ключ версии файла слоя, ссылки — значения ref в нём, свои
    коды — ещё дополнения слоя рядом."""
    layer = Path(layer)
    data, err = read_yaml(layer) if layer.is_file() else (None, "нет файла")
    if err or not isinstance(data, dict):
        return Index(own=frozenset(folder_supplements(layer.parent)))
    code = version_key(data)
    return Index(code=code, links=frozenset(refs_of(data)),
                 own=frozenset(({code} if code else set()) | folder_supplements(layer.parent)))


MAP_KEYS = {"map", "status", "elements", "links"}      # ключи индекса одной карты
INDEX_KEYS = ("map", "status", "elements", "links")    # они же по порядку — для сообщений
ELEMENT_KEYS = ("fields", "status", "owner", "kind", "file")   # ключи элемента индекса; kind и file модуль пропускает
RUN_KEYS = ("audit", "lenses", "refs", "findings")             # ключи корня прогона аудита


def index_form(d) -> str:
    """Форма индекса-словаря: map — одна карта {map, status, elements, links}; files — по файлам карт одной папки
    {<файл слоя>: индекс}; folders — по папкам {<папка>: {<файл слоя>: индекс}}, как у xpm.py index --json по всем
    картам и sim.py index --json по нескольким папкам; empty — пустой."""
    d = as_dict(d)
    if not d:
        return "empty"
    if MAP_KEYS & set(d):
        return "map"
    if all(str(k).endswith(".yaml") for k in d):
        return "files"
    return "folders"


def repo_root(folder, repo=None):
    """Корень репозитория, от которого индекс по папкам называет папку folder, — тот же, что у утилит методов: repo,
    если его передали (--repo), иначе репозиторий, где лежит модуль, — папка над .claude (у утилит — REPO =
    SKILL.parents[2]). У копии после git archive это корень копии, .git не нужен. → (корень или None, причина)."""
    root = Path(repo).resolve() if repo is not None else REPO.resolve()
    return (root, None) if root.is_dir() else (None, f"корня репозитория {show(root)} нет: --repo — папка")


def folder_key(d: dict, folder: Path, repo=None):
    """Ключ индекса по папкам, который называет папку folder: её путь от корня репозитория (repo_root), точно и целиком,
    а у папки вне корня — её абсолютный путь. Имя папки и хвост пути не подходят: так ключ подошёл бы и чужой папке с
    тем же концом пути. → (ключ или None, что не так словами)."""
    root, why = repo_root(folder, repo)
    if root is None:
        return None, why
    f = Path(folder).resolve()
    try:
        rel = f.relative_to(root).as_posix()
    except ValueError:
        rel = None
    keys = [str(k) for k in d]
    hits = [k for k in keys if (Path(k).resolve() == f if Path(k).is_absolute() else
                                rel is not None and Path(k).as_posix() == rel)]
    if len(hits) == 1:
        return hits[0], None
    if hits:
        return None, f"папку {show(f)} называют несколько ключей индекса: {', '.join(f'«{k}»' for k in hits)}"
    named = f"нужен путь папки от корня репозитория {show(root)} — «{rel}»" if rel is not None else \
        f"папка вне корня репозитория {show(root)}: передайте её корень (--repo, тот же, что у утилиты)"
    for k in keys:
        kp = Path(k)
        if not kp.is_absolute() and kp.parts and f.parts[-len(kp.parts):] == kp.parts:
            what = "имя папки" if len(kp.parts) == 1 else "хвост её пути, а не путь от корня"
            return None, (f"ключ индекса «{k}» — {what}: так он подошёл бы и чужой папке с тем же концом пути, а "
                          f"{named}")
    sample = ", ".join(sorted(keys)[:6]) + (" …" if len(keys) > 6 else "")
    if rel is None:
        return None, (f"папка {show(f)} — вне корня репозитория {show(root)}, а ключа с её абсолютным путём в индексе "
                      f"нет — ключи индекса: {sample}; передайте её корень (--repo, тот же, что у утилиты)")
    return None, f"в индексе нет папки «{rel}» (путь от корня репозитория {show(root)}) — ключи индекса: {sample}"


def entry_problem(v):
    """Почему запись карты в индексе не годится: пуста, не про карту или без её элементов — у карты всегда есть её
    адрес map и хотя бы её элемент map; None — годится. Без elements запись годится: элементы тогда не сверяются."""
    if isinstance(v, Index):
        return None if v.map else "в индексе нет адреса карты map — чьи это элементы, не понять"
    if not isinstance(v, dict):
        return f"запись карты в индексе — {_type_word(v)}, а не словарь {{map, status, elements, links}}"
    if not MAP_KEYS & set(v):
        return "в записи карты нет ключей индекса map, status, elements, links" + \
            (f" — в ней только {', '.join(f'«{k}»' for k in v)}" if v else " — она пуста")
    m = v.get("map")
    if not (isinstance(m, str) and MAP_ADDRESS.match(m)):
        return "в записи карты нет адреса карты map вида <код>:map:<карта>" + \
            (f" — стоит «{m}»" if m is not None else "")
    els = v.get("elements")
    if els is not None and not isinstance(els, dict):
        return f"elements — {_type_word(els)}, а не словарь {{адрес: элемент}}"
    if els is not None and not els:
        return ("elements пуст, а у карты всегда есть хотя бы её элемент map: по такому индексу слияние убрало бы "
                "решения у всех элементов — соберите индекс заново (карта читается?)")
    return None


def pick(indexes, layer=None, repo=None):
    """Индекс файла слоя layer из того, что передали: Index; индекс одной карты; индекс по файлам карт — по имени файла;
    индекс по папкам — по пути папки файла слоя от корня репозитория (folder_key), затем по имени файла. → (Index или
    None, что не так словами): индекса нет (None) — (None, None); передан, но пуст, без ключей индекса, без элементов
    или не этой карты — (None, причина): молча без индекса нельзя."""
    if indexes is None:
        return None, None
    if isinstance(indexes, Index):
        why = entry_problem(indexes)
        return (None, why) if why else (indexes, None)
    if not isinstance(indexes, dict):
        return None, f"индекс — {_type_word(indexes)}, а не словарь: передайте вывод <метод>.py index --json"
    form = index_form(indexes)
    if form == "empty":
        return None, ("индекс передан, но пуст: в нём нет ни одной карты — соберите его заново (карты читаются?); "
                      "без индекса его не передают вовсе")
    if form == "map":
        v = indexes
    elif layer is None:
        return None, "индекс по файлам карт или по папкам без файла слоя не выбрать: передайте layer"
    else:
        layer, d = Path(layer), indexes
        if form == "folders":
            key, why = folder_key(d, layer.parent, repo)
            if key is None:
                return None, why
            d = d[key]
            if not isinstance(d, dict) or not d:
                return None, f"в индексе папки «{key}» нет карт: " + ("она пуста" if isinstance(d, dict) else
                                                                        f"в ней {_type_word(d)}, а не словарь")
        v = d.get(layer.name)
        if v is None:
            files = ", ".join(sorted(map(str, d))) or "нет"
            return None, f"в индексе папки {show(layer.parent)} нет файла «{layer.name}» — файлы в нём: {files}"
    why = entry_problem(v)
    if why:
        return None, why
    return (v if isinstance(v, Index) else Index.of(v)), None


def folder_index(index, layer, repo=None) -> dict:
    """Индекс по файлам карт папки файла слоя layer — из индекса по файлам или по папкам; у других форм — пусто."""
    form = None if layer is None or isinstance(index, Index) else index_form(index)
    if form == "folders":
        key = folder_key(as_dict(index), Path(layer).parent, repo)[0]
        return as_dict(as_dict(index).get(key)) if key is not None else {}
    return as_dict(index) if form == "files" else {}


def elements_beside(index, layer, repo=None) -> dict:
    """Элементы других карт той же папки по индексу папки: {адрес: адрес карты}."""
    out = {}
    for name, v in folder_index(index, layer, repo).items():
        d = vars(v) if isinstance(v, Index) else as_dict(v)
        if name != Path(layer).name:
            for ref in (d.get("map"), *as_dict(d.get("elements"))):
                if sstr(ref):
                    out.setdefault(ref, sstr(d.get("map")) or name)
    return out


def maps_unseen(index, layer, address, repo=None) -> list:
    """Другие карты поверхности, которых нет в переданном индексе, — файлы карт рядом со слоем, а без файла слоя у
    второй карты address — основная: чьи элементы общего ряда в них, индекс не говорит."""
    if layer is None:
        return ["основная карта"] if "/" in address else []
    layer, known = Path(layer), folder_index(index, layer, repo)
    return [p.name for p in sorted(layer.parent.glob("*.yaml")) if p.is_file() and p.name != layer.name and
            p.name not in known and not is_context_file(p) and layer_problem(p) is None]


def complete(index=None, layer=None, repo=None):
    """Индекс карты для проверки и слияния: переданный индекс утилиты, дополненный тем, что выводится из файла слоя
    layer, — ссылками карты (у индекса без links) и кодом метода; без индекса — то, что выводится без слоя. Индекс
    другого метода, чем ключ версии файла слоя, не подходит. → (индекс, коды своих адресов, почему переданный индекс не
    подошёл — или None)."""
    layer = Path(layer) if layer is not None else None
    base = derive_index(layer) if layer is not None else Index()
    ix, why = pick(index, layer, repo)
    if ix is not None and base.code and code_of(ix.map) != base.code:
        ix, why = None, (f"индекс карты «{ix.map}» — метода «{code_of(ix.map)}», а {layer.name} — карта метода "
                         f"«{base.code}» (ключ версии в корне файла): индекс другого метода к ней не подходит")
    if ix is None:
        ix = base
    else:
        ix = dataclasses.replace(ix, links=ix.links if ix.links is not None else base.links,
                                 code=ix.code or base.code)
    own = ix.codes()
    if ix.elements is None and ix.own is None and layer is not None:
        own = own | folder_supplements(layer.parent)
    return ix, own, why


ELEMENT, LINKED, UNKNOWN = "элемент", "ссылка", "неизвестно"   # запись на своём месте или индекс этого не знает


def place(ref, ix: Index, own, kind: str) -> str:
    """Чем адрес ref записи вида kind (comments · changes · marks · findings) приходится этой карте — одна мерка для
    проверки и слияния. На своём месте: ELEMENT — элемент карты по индексу (сущность, карта, подготовка, запись
    дополнения слоя); LINKED — запись другого слоя или метода, на которую карта ссылается, а у ветки и метки — и запись
    соседней карты того же метода; UNKNOWN — индекс этого не знает. Не на своём: missing — своего элемента в карте
    нет; neighbor — запись соседней карты того же метода у находки или правки: её место — в файлах той карты;
    supplement — запись дополнения слоя не этой карты; foreign — запись другого слоя, на которую карта не ссылается;
    other — правка записи другого слоя: правка меняет только эту карту и подготовку; метод карты неизвестен (файл слоя
    не читается) — UNKNOWN."""
    code = code_of(ref)
    links = ix.links
    if code in own:
        if ix.elements is None:
            return UNKNOWN
        if ref in ix.elements:
            return ELEMENT
        if links is not None and ref in links:
            return LINKED if kind in ("comments", "marks") else "neighbor"
        return "missing"
    if kind == "changes":
        return "other" if ix.code else UNKNOWN
    if code in SUPPLEMENTS:
        return "supplement"
    if links is None:
        return UNKNOWN
    return LINKED if ref in links else "foreign"


def in_row(ref) -> bool:
    """Адрес из общего ряда карт поверхности (SHARED): имени второй карты в нём нет."""
    m = ADDRESS.match(ref)
    return m is not None and m.group(2) in SHARED.get(m.group(1), ())


def other_owner(ref, m, ix: Index, own, beside: dict):
    """Чей элемент ref, если он другой карты того же метода, чем карта m, или дополнение слоя не её, — словами; None —
    элемент этой карты, в том числе удалённый, либо запись другого слоя или метода. Находке и решению место в файлах
    той карты, чей элемент они называют (§4). Сначала решает индекс: элемент этой карты — её, элемент другой карты
    папки (beside) — той. Дальше — карта в адресе (§1), всё до id: у истории КРИ и её форм это только поверхность, ряд
    у её карт общий, а подготовка и дополнение (ia) — у основной карты."""
    a, b = (ADDRESS.match(x) if isinstance(x, str) else None for x in (ref, m))
    if a is None or b is None or b.group(2) != "map" or place(ref, ix, own, "findings") == ELEMENT:
        return None
    if ref in beside:
        return f"карты «{beside[ref]}»"
    (code, kind, rest), (mine, _, name) = a.groups(), b.groups()
    if code not in SUPPLEMENTS and code != mine:
        return None
    owner = (rest or "") if kind in WHOLE else (rest or "").rpartition("/")[0]
    if owner == (name.split("/")[0] if in_row(ref) else name):
        return None
    if not owner:
        return "карты, которую адрес не называет"
    return f"основной карты «{owner}» (дополнение {code})" if code in SUPPLEMENTS else f"карты «{code}:map:{owner}»"


# ------------------------------------------------------------------ проверка

@dataclass
class Finding:
    code: str              # CTX-…
    severity: str          # error · warning
    file: str              # имя файла общего контекста рядом с файлом слоя; у CTX-M02 — имя файла слоя
    message: str           # что нарушено — чем грозит: как исправить
    item: str = None       # запись: «ветка 3», «правка 5», «метка …», «находка …»; у находки о файле — None


MISSING_FIX = {
    "open": "элемент удалили или адрес с ошибкой; ветка ждёт решения: решите её или измените адрес",
    "mark": "метке не к чему относиться: снимите её или измените адрес",
    "finding": "находка без элемента карты остаётся только в отчёте аудита: следующий прогон её уберёт, или измените "
               "адрес",
    "machine": "решению не к чему относиться: уберите решение или измените адрес",
}
POLICY_KIND = {"open": "comments", "settled": "comments", "mark": "marks", "finding": "findings",
               "machine": "findings", "journal": "changes"}


def fields_words(fields) -> str:
    names = sorted(fields)
    return ", ".join(names[:12]) + (" …" if len(names) > 12 else "") if names else "полей нет"


MAP_FIX = "перенесите файл к его карте или, если карту переименовали либо в map опечатка, измените map и адреса " \
          "записей"


def other_map(m, ix: Index):
    """Чей файл, если в его map — адрес другой карты (CTX-M01), словами: карты индекса, а без её адреса — карты метода
    файла слоя. None — адрес той же карты, сверять не с чем или адрес не по форме: форму называет схема."""
    if not isinstance(m, str) or not MAP_ADDRESS.match(m):
        return None
    if ix.map:
        return f"карты «{ix.map}»" if m != ix.map else None
    return f"карты метода «{ix.code}»" if ix.code and code_of(m) != ix.code else None


class Checker:
    def __init__(self, layer: Path, index=None, repo=None, reported=()):
        self.layer = Path(layer)
        names = (reported,) if isinstance(reported, (str, os.PathLike)) else reported
        self.reported = any(x.name == self.layer.name and (len(x.parts) == 1 or x.resolve() == self.layer.resolve())
                            for x in map(Path, names))    # ошибку чтения файла назвала утилита; путь — целиком
        self.folder = self.layer.parent
        self.paths = {k: p for k, p in context_paths(self.layer).items() if p.is_file()}
        self.ix, self.own, self.index_problem = complete(index, self.layer, repo)
        self.beside = elements_beside(index, self.layer, repo)
        self.map = None                                   # карта индекса, а без неё — map файла находок
        self.items = []
        self._seen = set()
        self.lists = {}                                   # вид → записи-словари по порядку файла
        self.numbers = None if "changes" in self.paths else {}   # n → правка; None — журнал не прочитан
        self.lifecycle = set()                            # адреса, добавленные или удалённые в журнале

    def add(self, code, file, message, item=None):
        key = (code, file, message, item)
        if key in self._seen:
            return
        self._seen.add(key)
        self.items.append(Finding(code, RULES[code].severity, file, message, item))

    def run(self):
        if self.index_problem and self.paths:             # файлов рядом нет — проверять нечего, как у check_folder
            self.add("CTX-M02", self.layer.name, f"индекс утилиты не подошёл к карте: {self.index_problem} — "
                                                 "проверка шла без индекса, имя карты, элементы, поля и статусы "
                                                 "закрытия не сверены: передайте индекс этой карты (<метод>.py "
                                                 "index --json по её папке)")
        problem = layer_problem(self.layer)
        # файл слоя читается как есть, а строго — нет (повтор ключа, псевдонимы, метки конфликта git): утилита этого не
        # видит и теряет элементы, слияние отказывает — та же мерка; не читается вовсе — это называет утилита слоя
        loose = [x.removeprefix(f"{self.layer.name}: ") for x in layer_refusal(self.layer)[1:]] \
            if self.paths and not problem and isinstance(read_yaml(self.layer)[0], dict) else []
        for why in [] if self.reported else loose:        # одна причина — одна ошибка: утилита её уже назвала
            self.add("CTX-F04", self.layer.name, f"{why}; пока файл слоя так не читается, элементов карты по нему не "
                                                 "понять — записи файлов общего контекста о них не сверены, а слияние "
                                                 "находок отказывает")
        if loose:                                         # повтор ключа мог скрыть элемент, ссылку, статус: не гадаем
            self.ix = dataclasses.replace(self.ix, status=None, elements=None, links=None)
        for kind in KINDS:
            if kind in self.paths:
                if problem:
                    self.add("CTX-F01", self.paths[kind].name, problem)
                self.load(kind, self.paths[kind])
        if not problem:
            self.k_changes()          # журнал — до меток: метки ссылаются на правки
            self.k_comments()
            self.k_marks()
            self.k_findings()
        return sorted(self.items, key=lambda f: (SEV_ORDER[f.severity], KIND_ORDER.get(context_kind(f.file), 9)))

    # --- файл

    def load(self, kind, p: Path):
        f = p.name
        data, err, keys = load_context(p)
        if err:
            self.add("CTX-SCHEMA", f, f"файл {err}; пока он не читается, его записи не проверяются")
            return
        for problem in keys:
            self.add("CTX-SCHEMA", f, f"{problem}; до правки записи файла не проверяются")
        if keys:
            return
        if not isinstance(data, dict):
            self.add("CTX-SCHEMA", f, f"файл пуст или не словарь — в корне нужны context: 1, адрес карты map и список "
                                      f"{kind}")
            return
        for path, msg in schema_errors(data):
            self.add("CTX-SCHEMA", f, f"{fmt_path(path)}: {msg}")
        self.k_map(f, data.get("map"))
        lists = [k for k in KINDS if k in data]
        if kind not in lists:
            if lists:
                self.add("CTX-F02", f, f"по имени файла это {KIND_WORD[kind]} (список {kind}), а в корне — список "
                                       f"{', '.join(lists)}: приложение записей не найдёт — переименуйте файл по виду "
                                       "списка или перенесите записи в файл своего вида")
            return
        recs = data.get(kind)
        if isinstance(recs, list) and not recs:
            self.add("CTX-F03", f, f"список {kind} пуст — файла нет, пока ему нечего держать: удалите файл")
        self.lists[kind] = [r for r in as_list(recs) if isinstance(r, dict)]
        if kind == "changes":
            self.numbers = {}
        elif kind == "findings":
            self.map = self.ix.map or data.get("map")

    def k_map(self, f, m):
        want = other_map(m, self.ix)
        if want:
            self.add("CTX-M01", f, f"в map стоит «{m}», а файл лежит у {want} — записи лягут не той карте: "
                                   f"{MAP_FIX}")

    def name(self, kind) -> str:
        return self.paths[kind].name

    # --- элемент записи

    def check_ref(self, f, item, who, ref, field, policy):
        """policy: open — открытая ветка, settled — решённая ветка, mark, finding, machine — решение по машинной
        находке, journal — элемент правки. Место записи решает place — та же мерка, что у слияния."""
        if not isinstance(ref, str) or not ADDRESS.match(ref):
            return                                        # форму называет схема
        field = sstr(field)
        where = place(ref, self.ix, self.own, POLICY_KIND[policy])
        if where == ELEMENT:
            e = self.ix.elements[ref]
            if field and e.fields is not None and field not in e.fields:
                verb = "меняет поле" if policy == "journal" else "у поля"
                self.add("CTX-R02", f, f"{who} {verb} «{field}» элемента «{ref}», а такого поля у элемента нет — "
                                       "запись не ляжет на поле: возьмите ключ первого уровня по схеме слоя — "
                                       f"{fields_words(e.fields)}", item)
            return
        if policy in ("finding", "machine") and where in ("missing", UNKNOWN) and \
                other_owner(ref, self.map, self.ix, self.own, self.beside):
            where = "neighbor"         # элемент другой карты того же метода узнаётся и по адресу, как у слияния
        if where in (LINKED, UNKNOWN) or policy == "settled":
            return                     # решённая ветка у исчезнувшего элемента законна: находкой идёт только открытая
        if where == "missing" and policy == "journal":
            if ref not in self.lifecycle:
                self.add("CTX-R01", f, f"{who} меняет {el(ref, field)}, а такого элемента в карте нет и журнал не "
                                       "говорит, куда он делся, — ни добавления, ни удаления: журнал не сводится с "
                                       "картой — измените адрес элемента", item)
        elif where == "missing":
            self.add("CTX-R01", f, f"{who} у {el(ref, field)}, а такого элемента в карте нет — {MISSING_FIX[policy]}",
                     item)
        elif where in ("other", "neighbor") and policy == "journal":
            self.add("CTX-R01", f, f"{who} меняет «{ref}» — запись другой карты, слоя или метода, а правка меняет "
                                   "только эту карту, разбор или подготовку: измените адрес", item)
        elif where == "neighbor":
            self.add("CTX-R01", f, f"{who} у «{ref}» — записи соседней карты того же метода: находке и решению место в "
                                   "файлах той карты, чей элемент они называют, — перенесите запись туда", item)
        elif where == "supplement":
            self.add("CTX-R01", f, f"{who} у «{ref}» — записи дополнения слоя лежат в файлах основной карты: "
                                   "перенесите запись туда", item)
        else:
            self.add("CTX-R01", f, f"{who} у «{ref}», а карта на эту запись другого слоя не ссылается — в файлах карты "
                                   "лежат записи о её элементах и о записях, на которые она ссылается: измените адрес "
                                   "или свяжите карту с записью", item)

    # --- комментарии

    def k_comments(self):
        if "comments" not in self.lists:
            return
        f, seen, top = self.name("comments"), set(), None
        for c in self.lists["comments"]:
            i = num(c.get("id"))
            item = f"ветка {i if i is not None else '?'}"
            if i is not None:
                if i in seen:
                    self.add("CTX-C01", f, f"номер ветки {i} повторяется — ветки не различить: новой ветке — следующий "
                                           "свободный номер", item)
                elif top is not None and i < top:
                    self.add("CTX-C01", f, f"ветка {i} стоит после ветки {top} — новое идёт в конец, номера растут по "
                                           "порядку файла: верните ветку на её место", item)
                seen.add(i)
                top = i if top is None else max(top, i)
            last = None
            for k, p in enumerate(as_list(c.get("posts")), 1):
                t = parse_at(as_dict(p).get("at"))
                if t is None:
                    continue
                if last is not None and t < last:
                    self.add("CTX-C01", f, f"запись {k} ветки {i if i is not None else '?'} раньше предыдущей — "
                                           "записи ветки идут по порядку: первая — вопрос, дальше ответы; измените "
                                           "время или порядок записей", item)
                    break
                last = t
            policy = "open" if c.get("state") == "открыт" else "settled"
            self.check_ref(f, item, item, c.get("ref"), c.get("field"), policy)

    # --- журнал правок

    def k_changes(self):
        if "changes" not in self.lists:
            return
        f, recs = self.name("changes"), self.lists["changes"]
        expected, seen = 1, set()
        whole = all((num(c.get("n")) or 0) >= 1 for c in recs)   # номер не по форме называет схема
        for c in recs:
            n = num(c.get("n"))
            if n is None or not whole:
                if n is not None:
                    self.numbers.setdefault(n, c)
                continue
            item = f"правка {n}"
            if n in seen:
                self.add("CTX-N01", f, f"номер правки {n} повторяется — версия карты и столкновения считаются по "
                                       "номеру: у каждой правки свой номер по порядку", item)
            elif n > expected:
                gap = f"нет правки {expected}" if n == expected + 1 else f"нет правок {expected}–{n - 1}"
                head = f"журнал начинается с правки {n}" if expected == 1 else f"после правки {expected - 1} идёт {n}"
                self.add("CTX-N01", f, f"{head}: {gap} — журнал выгружается весь, по порядку с 1, иначе история "
                                       "пропадёт на другом устройстве: верните пропущенные правки", item)
            elif n < expected:
                self.add("CTX-N01", f, f"правка {n} стоит после правки {expected - 1} — журнал идёт по порядку n: "
                                       "верните правку на её место", item)
            seen.add(n)
            expected = max(expected, n + 1)
            self.numbers.setdefault(n, c)
        for c in recs:
            for it in as_list(c.get("items")):
                if isinstance(it, dict) and it.get("op") in ("добавление", "удаление") and sstr(it.get("ref")):
                    self.lifecycle.add(it["ref"])
        pending = []        # (n, элементы, правка разбора): неразобранная — до сих пор, разобранная — до decided.n
        for c in recs:
            n = num(c.get("n"))
            who = f"правка {n if n is not None else '?'}"
            self.k_status(f, who, c)
            self.k_review(f, who, n, c)
            self.k_claims(f, who, c)
            els = []
            for it in as_list(c.get("items")):
                if not isinstance(it, dict):
                    continue
                self.check_ref(f, who, who, it.get("ref"), it.get("field"), "journal")
                if sstr(it.get("ref")):
                    els.append((it["ref"], sstr(it.get("field"))))
            # разобранную правку уже видел человек: бывшее столкновение после разбора — не находка
            if c.get("action") not in REVIEW and c.get("state") != "столкновение" and not c.get("decided"):
                for un, uels, until in pending:
                    if until is not None and (n is None or n >= until):
                        continue                          # правку уже разобрали
                    hit = next((x for x in els for y in uels if overlap(x, y)), None)
                    if hit:
                        whose = f"неразобранной правки {un}" if until is None else \
                            f"правки {un}, пока её не разобрали (разбор — правка {until})"
                        self.add("CTX-N03", f, f"{who} меняет {el(*hit)} — элемент {whose}: такой элемент правят "
                                               "только разбором — подтвердить, отклонить или подтвердить и "
                                               "изменить, — а новая правка агента дописывается в неразобранную", who)
            state, dn = c.get("state"), num(as_dict(c.get("decided")).get("n"))
            if state in UNRESOLVED:
                pending.append((n if n is not None else "?", els, None))
            elif state in RESOLVED and n is not None and dn is not None and dn > n:
                pending.append((n, els, dn))

    def k_claims(self, f, who, c):
        """Формулировки правки агента приходят допущением: в after нет новой формулировки «подтверждено» — ни в claim,
        ни в значениях claims, по всему значению; у изменения — там, где в before на том же пути её не было."""
        if sstr(c.get("by")) != AGENT or c.get("action") in (PULL, *REVIEW):
            return                     # перенос несёт claim файлов, разбор агента называет CTX-N02
        for it in as_list(c.get("items")):
            if not isinstance(it, dict) or "after" not in it:
                continue
            field = sstr(it.get("field"))
            after = claim_states(it.get("after"), field)
            before = {} if it.get("op") == "добавление" else claim_states(it.get("before"), field)
            hits = [p for p, st in after.items() if st == "подтверждено" and before.get(p) != "подтверждено"]
            if hits:
                where = ", ".join(".".join(p) or "claim" for p in hits[:3]) + (" …" if len(hits) > 3 else "")
                self.add("CTX-N05", f, f"{who} агента несёт в {el(it.get('ref'), field)} формулировку «подтверждено» "
                                       f"({where}) — правка агента приходит допущением, подтверждает её человек "
                                       "разбором: confirm ставит «подтверждено» с by разбора — поставьте claim.state: "
                                       "допущение", who)

    def k_review(self, f, who, n, c):
        """decided.n разобранной правки — её разбор: confirm или reject этого журнала, позже неё, от того же
        человека."""
        state, d = c.get("state"), as_dict(c.get("decided"))
        dn = num(d.get("n"))
        if state not in RESOLVED or dn is None or dn < 1:
            return                                        # форму разбора называет схема
        r = self.numbers.get(dn)
        want = "confirm" if state == "подтверждено" else "reject"
        if r is None:
            self.add("CTX-N04", f, f"{who} разобрана правкой {dn}, а такой правки в журнале нет — разбор не найти: "
                                   "измените decided.n", who)
        elif r.get("action") not in REVIEW:
            self.add("CTX-N04", f, f"{who} разобрана правкой {dn}, а это не разбор, а {r.get('action') or '?'} — "
                                   "правку разбирают правкой confirm или reject: измените decided.n", who)
        elif r.get("action") != want:
            self.add("CTX-N04", f, f"{who} — «{state}», а правка {dn} — {r.get('action')}: подтверждает confirm, "
                                   "отклоняет reject — измените state или decided.n", who)
        elif n is not None and dn <= n:
            self.add("CTX-N04", f, f"{who} разобрана правкой {dn}, а разбор идёт после разобранной правки: измените "
                                   "decided.n", who)
        elif sstr(d.get("by")) and sstr(r.get("by")) and d.get("by") != r.get("by"):
            self.add("CTX-N04", f, f"{who}: в decided by «{d.get('by')}», а разбор {dn} сделал «{r.get('by')}» — "
                                   "разобрал тот, чья правка confirm или reject: измените by", who)

    def k_status(self, f, who, c):
        by, action, state = sstr(c.get("by")), sstr(c.get("action")), sstr(c.get("state"))
        agent = by == AGENT
        if action in REVIEW and agent:
            self.add("CTX-N02", f, f"{who} — {action} от агента, а разбирает правку только человек: confirm и reject — "
                                   "правки человека", who)
        elif action == PULL and state:
            self.add("CTX-N02", f, f"{who} — перенос pull со статусом «{state}», а перенос идёт без статуса: допущения "
                                   "в нём — по claim файлов; уберите state", who)
        elif agent and not state and action != PULL:
            self.add("CTX-N02", f, f"{who} агента без статуса — правка агента приходит допущением и ждёт разбора "
                                   "человека: поставьте state: допущение", who)
        if not agent and state == "допущение":
            self.add("CTX-N02", f, f"{who} человека со статусом «допущение» — правка человека вносится сразу и "
                                   "допущением не бывает: уберите state", who)
        if sstr(as_dict(c.get("decided")).get("by")) == AGENT:
            self.add("CTX-N02", f, f"{who} разобрана агентом — разбирает правку только человек: в decided — подпись "
                                   "человека", who)

    # --- метки

    def k_marks(self):
        if "marks" not in self.lists:
            return
        f, seen = self.name("marks"), set()
        for m in self.lists["marks"]:
            ref, field, kind = sstr(m.get("ref")), sstr(m.get("field")), sstr(m.get("kind"))
            item = f"метка {ref or '?'}" + (f" · {field}" if field else "")
            who = f"метка «{kind or '?'}»"
            if ref and kind:
                if (ref, field, kind) in seen:
                    self.add("CTX-K01", f, f"на {el(ref, field)} — вторая метка вида «{kind}»: на элементе одна метка "
                                           "вида, повторный каскад её обновляет — оставьте одну", item)
                seen.add((ref, field, kind))
            frm = num(m.get("from"))
            if frm is not None and frm >= 1 and self.numbers is not None:
                c = self.numbers.get(frm)
                if c is None:
                    self.add("CTX-K02", f, f"метка у {el(ref, field)} от правки {frm}, а такой правки в журнале нет — "
                                           "метку не снять вместе с её правкой: измените from, у ручной метки его "
                                           "нет", item)
                else:
                    self.k_cascade(f, item, ref, field, m, frm, c)
            self.check_ref(f, item, who, ref, field, "mark")
            if ref:
                self.k_closed(f, item, ref, field)

    def k_cascade(self, f, item, ref, field, m, frm, c):
        cby, mby = sstr(c.get("by")), sstr(m.get("by"))
        if c.get("action") == PULL:
            self.add("CTX-K03", f, f"метка у {el(ref, field)} от переноса pull (правка {frm}) — перенос каскадных "
                                   "меток не ставит: снимите метку или поставьте её вручную, без from", item)
        elif c.get("state") == "отклонено":
            self.add("CTX-K03", f, f"метка у {el(ref, field)} от правки {frm}, а правку отклонили — с отклонённой "
                                   "правкой уходят и её метки: снимите метку", item)
        elif cby and mby and cby != mby:
            self.add("CTX-K03", f, f"метка у {el(ref, field)} от правки {frm} с by «{mby}», а автор правки — "
                                   f"«{cby}»: у метки по каскаду by — автор её правки", item)

    def k_closed(self, f, item, ref, field):
        whole = self.ix.status or as_element((self.ix.elements or {}).get(self.ix.map)).status
        if whole == "stable":
            self.add("CTX-K04", f, f"карта закрыта (stable), а на {el(ref, field)} открытая метка — открытая метка не "
                                   "даёт закрыть карту: проверьте элемент и снимите метку или верните карту в работу "
                                   "(draft)", item)
            return
        els, cur, guard = self.ix.elements or {}, ref, set()
        while cur and cur not in guard:
            guard.add(cur)
            e = els.get(cur)
            if e is None:
                return
            if e.status == "stable":
                if cur == ref:
                    self.add("CTX-K04", f, f"на {el(ref, field)} открытая метка, а элемент закрыт (stable) — открытая "
                                           "метка не даёт закрыть элемент: проверьте его и снимите метку или верните "
                                           "элемент в работу (draft)", item)
                else:
                    self.add("CTX-K04", f, f"на {el(ref, field)} открытая метка, а запись «{cur}», закрытию которой "
                                           "элемент мешает, закрыта (stable) — открытая метка не даёт её закрыть: "
                                           "проверьте элемент и снимите метку или верните запись в работу (draft)",
                             item)
                return
            cur = e.owner

    # --- находки

    def k_findings(self):
        if "findings" not in self.lists:
            return
        f, seen = self.name("findings"), set()
        for r in self.lists["findings"]:
            code, ref, field = record_key(r)
            item = record_words(r)
            if code and ref:
                if (code, ref, field) in seen:
                    self.add("CTX-A01", f, f"находка {code} у {el(ref, field)} повторяется — по code, ref и field "
                                           "прогон узнаёт ту же находку: оставьте одну запись", item)
                seen.add((code, ref, field))
            audit = sstr(r.get("audit"))
            machine = bool(audit and TOOL.match(audit))
            if machine and self.ix.code and audit != f"{self.ix.code}.py":
                self.add("CTX-A03", f, f"решение по находке {code or '?'} утилиты {audit}, а карта — метода "
                                       f"«{self.ix.code}»: утилита {self.ix.code}.py решений чужой утилиты не "
                                       f"читает, и решение не сработает — измените audit на {self.ix.code}.py или "
                                       "уберите решение", item)
            who = f"решение по машинной находке {code or '?'}" if machine else f"находка {code or '?'}"
            self.check_ref(f, item, who, ref, field, "machine" if machine else "finding")


def check(layer, index=None, repo=None, reported=()) -> list:
    """Файлы общего контекста карты или разбора рядом с файлом слоя layer: схема и правила CTX-…. index — индекс слоя
    (Index, словарь одной карты или вывод утилиты по файлам карт или по папкам); без него — то, что выводится без слоя.
    repo — корень репозитория для ключей индекса по папкам; без него — репозиторий, где лежит модуль, как у утилит.
    reported — имена файлов слоя этой папки, ошибку чтения которых утилита уже назвала: CTX-F04 о них нет, а записи об
    их элементах так же не сверяются. Путь с папкой сравнивается целиком: одноимённый файл другой папки — не тот."""
    return Checker(Path(layer), index, repo, reported).run()


def strays(folder) -> list:
    """Файлы общего контекста в папке, которые лежат не рядом с картой или разбором: файла слоя нет, это дополнение
    слоя или подготовка (CTX-F01)."""
    out = []
    for p in sorted(Path(folder).iterdir()):
        k = context_kind(p.name) if p.is_file() else None
        why = layer_problem(p.parent / layer_name(p.name, k)) if k else None
        if why:
            out.append(Finding("CTX-F01", RULES["CTX-F01"].severity, p.name, why))
    return out


def map_layers(folder) -> list:
    """Файлы карт и разборов папки, рядом с которыми есть файлы общего контекста."""
    folder, names = Path(folder), []
    for p in sorted(folder.iterdir()):
        k = context_kind(p.name) if p.is_file() else None
        if k and layer_name(p.name, k) not in names:
            names.append(layer_name(p.name, k))
    return [n for n in names if layer_problem(folder / n) is None]


def check_folder(folder, indexes=None, repo=None, reported=()) -> list:
    """Все файлы общего контекста папки: у каждой карты рядом — check по её индексу из indexes ({<файл слоя>: индекс}
    или по папкам, как у sim.py index --json), без него — то, что выводится без слоя; остальные — strays. reported —
    как у check: файлы слоя, ошибку чтения которых утилита уже назвала."""
    out = []
    for name in map_layers(folder):
        out += check(Path(folder) / name, indexes, repo, reported)
    return out + strays(folder)


# ------------------------------------------------------------------ решения по машинным находкам

@dataclass(frozen=True)
class Decision:
    state: str             # править · принята · ложная
    by: str = None
    at: str = None
    why: str = None
    severity: str = None   # тяжесть в записи на момент решения


def decisions(layer, tool: str) -> dict:
    """Решения человека по машинным находкам утилиты tool (sim.py) из файла находок карты: {(code, ref, field):
    Decision}. Запись решения — audit: tool, lens: check. Из файла, который не читается или с ошибкой ключей, решений
    нет; решения нет и у записи с ошибкой схемы и у ключа, который повторяется (CTX-A01): находки видны, а ошибку файла
    или записи называет check."""
    p = context_paths(layer)["findings"]
    data = load_context(p)[0] if p.is_file() else None
    out, records = {}, [r for r in as_list(as_dict(data).get("findings")) if isinstance(r, dict)]
    twice = {k for k, n in Counter(record_key(r) for r in records).items() if n > 1}   # CTX-A01: какая в силе — неясно
    for r in records:
        if r.get("audit") != tool or r.get("lens") != CHECK_LENS or record_key(r) in twice or \
                schema_errors(r, "finding"):              # испорченная запись решением не считается — её называет check
            continue
        code, ref, state = sstr(r.get("code")), sstr(r.get("ref")), r.get("state")
        if code and ref and state in DECIDED:
            d = as_dict(r.get("decided"))
            out.setdefault((code, ref, sstr(r.get("field"))),
                           Decision(state, sstr(d.get("by")), sstr(d.get("at")), sstr(d.get("why")),
                                    sstr(r.get("severity"))))
    return out


def finding_parts(f):
    """(код, тяжесть, ref, field) находки утилиты: атрибуты объекта или ключи словаря."""
    get = f.get if isinstance(f, dict) else (lambda k: getattr(f, k, None))
    return get("code"), get("severity"), get("ref"), get("field")


RULE_CODE = re.compile(r"^[A-Z][A-Z0-9]*(?:-[A-Z0-9]+)+$")      # код правила утилиты: SIM-C05, IA-Z07, HM-R08


def rule_codes(acts) -> frozenset:
    """acts → множество кодов: любая коллекция кодов, строка — один код, None — пусто; словарь — {код: true или
    false}, в силе коды с true. Элемент не код правила — несколько кодов одной строкой, другой регистр, не строка, — и
    значение словаря не true и не false — ValueError: такой acts молча не действовал бы."""
    if isinstance(acts, Mapping):
        odd = [k for k, v in acts.items() if not isinstance(v, bool)]
        if odd:
            raise ValueError(f"acts: у {', '.join(map(repr, odd[:5]))} значение не true и не false — словарь acts — "
                             "{код: true или false}, как признак act в реестре утилиты")
        items, on = list(acts), [k for k, v in acts.items() if v]
    else:
        items = [] if acts is None else [acts] if isinstance(acts, (str, bytes, bytearray)) else list(acts)
        on = items
    bad = [x for x in items if not (isinstance(x, str) and RULE_CODE.match(x))]
    if bad:
        raise ValueError(f"acts: {', '.join(map(repr, bad[:5]))} — не код правила вида SIM-C05: acts — коллекция кодов "
                         "из реестра утилиты, по коду на элемент, той же формы, что code её находок")
    return frozenset(on)


def apply_decisions(found, layer, tool: str, key=None, acts=()):
    """Находки утилиты tool по карте layer без решённых человеком предупреждений и подсказок. found — все её находки,
    чьи записи лежат в файлах этой карты; находки CTX-… утилита добавляет после. key(f) → (код, тяжесть, ref, field),
    по умолчанию — finding_parts. Тяжесть — та, что у находки сейчас: у закрытой записи утилита её поднимает.
    acts — коды правил, чью находку решением не закрывают (act в реестре утилиты); код не по форме — ValueError
    (rule_codes). Решением закрывают суждение: проверка могла ошибиться или так задумано. Код — в acts, когда не
    выполнено условие закрытия или требование канона (его выполняют или отмечают в самой записи: «отказов нет»,
    «отложено»); когда формулировка ждёт подтверждения, читаемый вид устарел, срок прошёл или замер вышел за границу;
    когда ключ находки один на несколько случаев, например на все связи элемента. В ключе нет ни текста, ни даты, и
    решение скрыло бы другие такие находки и новые. → (что показать и считать, находки CTX-A02): решение «принята» или
    «ложная» не действует на ошибке и на коде из acts — находка остаётся, а рядом — CTX-A02, одна на решение, сколько
    бы находок ни было с его ключом. «Править» находку не снимает нигде, и CTX-A02 при нём нет."""
    acts = rule_codes(acts)
    dec = decisions(layer, tool)
    if not dec:
        return list(found), []
    file = context_paths(layer)["findings"].name
    kept, extra, told = [], [], set()
    for f in found:
        code, sev, ref, field = (key or finding_parts)(f)
        at = (code, ref, sstr(field))
        d = dec.get(at) if code and ref else None
        if d is None or d.state not in SETTLED:
            kept.append(f)
            continue
        if code in acts:
            why = (f"находку {code} у {el(ref, at[2])} решением не закрывают, а в файле находок решение "
                   f"«{d.state}»: в ключе находки нет ни текста, ни даты, и решение скрыло бы другие такие находки и "
                   "новые, поэтому не действует — снимите находку действием: выполните, чего она требует, или "
                   "отметьте это в самой записи, — а решение уберите или поменяйте на «править»; ошиблась сама "
                   "проверка — запись в бэклог шаблона (CLAUDE.md §10), без решения")
        elif sev in ("error", "ошибка"):
            why = (f"находка {code} у {el(ref, at[2])} — ошибка утилиты, а в файле находок решение «{d.state}»: ошибку "
                   "утилиты решением не снимают — исправьте карту или поменяйте решение на «править»")
        else:
            continue                                      # решение действует: находку не показывают и не считают
        kept.append(f)
        if at in told:
            continue                                      # CTX-A02 — одна на решение
        told.add(at)
        extra.append(Finding("CTX-A02", RULES["CTX-A02"].severity, file, why,
                             f"находка {code} · {ref}" + (f" · {field}" if at[2] else "")))
    return kept, extra


# ------------------------------------------------------------------ слияние находок прогона

@dataclass(frozen=True)
class Bounds:
    """Границы прогона: аудит, лучи (углы) и элементы, которые прогон проходил; refs None — вся карта."""
    audit: str
    lenses: tuple
    refs: frozenset = None

    @classmethod
    def of(cls, obj):
        """Границы из Bounds или словаря {audit, lenses, refs}. Прогон — у скилла аудита из AUDITS: утилита слоя
        прогона не делает, её решения пишет человек, поэтому audit утилиты и луч check в границах — MergeError."""
        if isinstance(obj, Bounds):
            obj = {"audit": obj.audit, "lenses": list(obj.lenses), "refs": None if obj.refs is None else list(obj.refs)}
        d, problems = as_dict(obj), []
        audit, lenses, refs = d.get("audit"), d.get("lenses"), d.get("refs")
        if not sstr(audit):
            problems.append("границы прогона: нет audit — скилл аудита, чей это прогон")
        elif audit not in AUDITS:
            problems.append(f"границы прогона: «{audit}» — не скилл аудита: прогон бывает у {', '.join(AUDITS)}; "
                            "решения по машинным находкам утилиты пишет человек, прогон их не трогает")
        if not isinstance(lenses, (list, tuple)) or not all(sstr(x) for x in lenses):
            problems.append("границы прогона: lenses — список лучей или углов, которые прогон проходил")
        elif CHECK_LENS in lenses:
            problems.append("границы прогона: луч check — у машинных находок утилиты, а не у прогона аудита: уберите "
                            "его из lenses")
        if refs is not None and (not isinstance(refs, list) or not all(sstr(x) for x in refs)):
            problems.append("границы прогона: refs — список адресов элементов, которые прогон проходил; без refs — "
                            "вся карта")
        if problems:
            raise MergeError(problems)
        return cls(audit, tuple(lenses), None if refs is None else frozenset(refs))


@dataclass
class Merged:
    doc: dict = None                                     # новый документ файла находок; None — файла нет
    added: list = dataclasses.field(default_factory=list)      # ключи (code, ref, field) добавленных
    updated: list = dataclasses.field(default_factory=list)
    removed: list = dataclasses.field(default_factory=list)
    report: list = dataclasses.field(default_factory=list)     # находки прогона без элемента карты — только в отчёт
    taken: list = dataclasses.field(default_factory=list)      # находки прогона, чей ключ занят записью другого
    #                                                            аудита, луча вне прогона или решением утилиты
    neighbor: list = dataclasses.field(default_factory=list)   # находки прогона у записи соседней карты того же
    #                                                            метода: им место в файлах той карты
    left: list = dataclasses.field(default_factory=list)       # записи файла у элемента соседней карты того же
    #                                         метода: слияние их не трогает, перенести велит CTX-R01; {code, ref, field,
    #                                         state, owner}, owner — чей элемент словами
    lost: list = dataclasses.field(default_factory=list)       # решения «принята» и «ложная», убранные: их элемента
    #                                                            нет в карте; записи целиком


def record_key(r):
    return sstr(r.get("code")), sstr(r.get("ref")), sstr(r.get("field"))


def record_words(r) -> str:
    """Запись находки словами: «находка <код> · <адрес> · <поле>»."""
    code, ref, field = record_key(as_dict(r))
    return f"находка {code or '?'} · {ref or '?'}" + (f" · {field}" if field else "")


def ordered(r: dict) -> dict:
    out = {k: r[k] for k in RECORD_ORDER if k in r}
    out.update((k, v) for k, v in r.items() if k not in out)
    return out


ON_PLACE = (ELEMENT, LINKED, UNKNOWN)


def doc_problems(doc) -> list:
    """Что в документе файла находок не даёт его сливать: ошибки схемы и календаря at — те же, что у check, с записью
    словами. Схема пропускает и файл другого вида, без findings, — слияние стёрло бы его записи."""
    swell = swell_problem(doc, data_kids)                 # документ без файла: псевдонимы — общие объекты Python
    if swell:
        return [f"(корень): {swell}"]
    out = []
    for path, msg in schema_errors(doc):
        records = as_list(as_dict(doc).get("findings"))
        inside = path[:1] == ["findings"] and len(path) > 1 and isinstance(path[1], int) and path[1] < len(records)
        out.append(fmt_path(path) + (f" ({record_words(records[path[1]])})" if inside else "") + f": {msg}")
    if not out and "findings" not in doc:
        lists = ", ".join(k for k in KINDS if k in doc)
        out.append(f"(корень): в файле находок список {lists} вместо findings — слияние потеряло бы его записи: "
                   "перенесите их в файл своего вида")
    return out


def map_problems(doc, ix: Index, given) -> list:
    """Почему документ — не той карты, для которой идёт слияние (CTX-M01): её называют индекс (без адреса в нём — метод
    файла слоя, как у check) и параметр map. Не названа — сверять не с чем. Сам map слияние не меняет."""
    m = as_dict(doc).get("map")
    wants = [f"{x} ({where})" for x, where in (
        (other_map(m, ix), "по индексу" if ix.map else "по файлу слоя"),
        (other_map(m, Index(map=given)) if given else None, "параметр map")) if x]
    return [f"в map стоит «{m}», а слияние идёт для {' и для '.join(wants)}: это файл другой карты, и прогон убрал бы "
            f"решения в его записях, как у исчезнувших элементов, — {MAP_FIX} (CTX-M01)"] if wants else []


CONFLICT = re.compile(r"^(?:<{7}|={7}|>{7})(?: |$)", re.M)        # метки конфликта git в начале строки


def layer_refusal(layer) -> list:
    """Почему слияние не идёт по файлу слоя layer — строками: файла нет, он не читается, в нём метки конфликта git или
    это не карта (не словарь с ключом версии метода, дополнение слоя или подготовка). По такому файлу не понять, какие
    элементы есть в карте, и прогон убрал бы решения, как у исчезнувших элементов. Файл читается строго: повтор ключа
    на любом уровне — тоже отказ, утилита слоя читает его как есть и молча теряет элемент. [] — карта читается."""
    layer = Path(layer)
    head = (f"файл слоя {show(layer)} не годится — по нему не понять, какие элементы есть в карте, и прогон убрал бы "
            "решения человека, как у исчезнувших элементов: файл находок не тронут — исправьте файл слоя, потом "
            "сливайте")
    if not layer.is_file():
        return [head, f"{layer.name}: файла нет — файл находок лежит рядом с файлом своей карты"]
    try:
        text = layer.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        text = None                                       # что не так, скажет read_yaml
    m = CONFLICT.search(text) if text is not None else None
    if m:
        return [head, f"{layer.name}: метки конфликта git (строка {text.count(chr(10), 0, m.start()) + 1}) — "
                      "разрешите конфликт"]
    keys = []

    def strict(t):                                        # повтор ключа терял бы элементы, и решения ушли бы с ними
        data, errors = parse_yaml(t, merge=True)
        keys.extend(errors)
        return data

    data, err = read_yaml(layer, strict)
    if err:
        return [head, f"{layer.name}: файл {err}"]
    if keys:
        return [head, *(f"{layer.name}: {k}" for k in keys)]
    if not isinstance(data, dict):
        return [head, f"{layer.name}: файл пуст или не словарь — в нём нет карты"]
    why = layer_problem(layer)                            # дополнение слоя, подготовка, нет ключа версии метода
    return [head, why] if why else []


def refusal(name, problems) -> MergeError:
    """Отказ слияния на испорченном файле name (None — документ без файла): он не тронут, сначала его правят."""
    what, fix = ("документ находок", "документ") if name is None else \
        (f"файл находок {name}" if context_kind(name) == "findings" else f"файл {name}", "файл")
    return MergeError([f"{what} с ошибками — по испорченной записи решение человека можно понять неверно или "
                       f"потерять, поэтому слияние его не трогает: исправьте {fix}, потом сливайте", *problems])


def merge(doc, found, bounds, index=None, map=None, layer=None, repo=None) -> Merged:  # noqa: A002 — map — ключ канона
    """Слить находки прогона аудита с документом файла находок (§4, «Находка аудита»). doc — текущий документ или None;
    found — находки прогона в форме записи §4 без state и decided; bounds — Bounds или {audit, lenses, refs};
    index — индекс слоя; layer — файл слоя: из него индекс дополняется ссылками карты, как у check; repo — корень
    репозитория для ключей индекса по папкам (без него — репозиторий модуля, как у утилит); map — адрес карты:
    его получает новый файл (без него — адрес из индекса), а документ, который уже есть, должен быть этой карты и карты
    индекса, иначе — MergeError (CTX-M01). Прогон трогает только записи своего аудита в своих границах — лучи и
    элементы прогона. Среди них по ключу code + ref + field: открытую и «править» — обновить, state и decided не трогая;
    новую — в конец со state: открыта; «принята» и «ложная» — не поднимать; открытые и «править», которых прогон не
    дал, уходят, «принята» и «ложная» — когда их элемента нет: его удалили, или карта не ссылается на запись другого
    слоя. Ключ занят записью другого аудита, луча вне прогона или решением утилиты — находка прогона в taken, файл не
    трогается. Находка прогона у записи соседней карты того же метода — в neighbor: ей место в файлах той карты; без
    элемента карты — в report: только в отчёт аудита. Машинная находка (луч check) в прогоне, audit утилиты или луч
    check в границах — MergeError; индекс по файлам карт без layer — тоже. Файла слоя нет, он не читается или это не
    карта (layer_refusal) — MergeError: по нему не понять, какие элементы есть. Индекс передан, но пуст, без карты, без
    элементов, другого метода или для другой папки — тоже. Документ с ошибкой (doc_problems) не сливается —
    MergeError: по испорченной записи решение человека можно понять неверно или потерять. Запись у элемента соседней
    карты того же метода слияние не трогает — она в left, перенести её велит CTX-R01, а находка прогона у такого
    элемента — в neighbor. Решение, чьего элемента из общего ряда в индексе карты нет, — отказ, если рядом есть карта,
    которой в индексе нет: там ли элемент, не понять. Повтор ключа (CTX-A01) — отказ, когда хоть одна из записей в
    границах прогона: какая в силе, по файлу не понять, и исход решал бы их порядок; повтор вне границ и другие находки
    проверки — не про схему — слиянию не мешают."""
    bounds = Bounds.of(bounds)
    if layer is None and index_form(index) in ("files", "folders"):
        raise MergeError(["индекс по файлам карт или по папкам (как у xpm.py и sim.py index --json) — передайте layer: "
                          "по файлу слоя слияние выбирает индекс карты и дополняет его ссылками карты"])
    broken = layer_refusal(layer) if layer is not None else []
    if broken:
        raise MergeError(broken)
    ix, own, why = complete(index, layer, repo)
    if why:
        what = f"файлу слоя {show(layer)}" if layer is not None else "документу"
        raise MergeError([f"индекс утилиты не подошёл к {what}: {why} — передайте индекс этой карты (<метод>.py index "
                          "--json по её папке)"])
    name = context_paths(layer)["findings"].name if layer is not None else None
    if doc is None and map is not None:                   # новый файл: адрес — той же карты, что индекс и файл слоя
        if not (isinstance(map, str) and MAP_ADDRESS.match(map)):
            wrong = f"«{map}» — не адрес карты <код>:map:<карта>"
        elif ix.map and map != ix.map:
            wrong = f"«{map}», а индекс — карты «{ix.map}»"
        else:
            wrong = f"«{map}» — метода «{code_of(map)}», а файл слоя — метода «{ix.code}»" \
                if ix.code and code_of(map) != ix.code else None
        if wrong:
            raise MergeError([f"адрес карты нового файла находок (map, --map) {wrong} — записи легли бы не той карте: "
                              "передайте адрес этой карты или не передавайте его, тогда он возьмётся из индекса "
                              "(CTX-M01)"])
    spoiled = doc_problems(doc) + map_problems(doc, ix, map) if doc is not None else []
    if spoiled:
        raise refusal(name, spoiled)
    problems, run, keys = [], [], set()
    for k, f in enumerate(found if isinstance(found, list) else [], 1):
        if not isinstance(f, dict):
            problems.append(f"находка прогона {k}: не словарь")
            continue
        if f.get("lens") == CHECK_LENS:
            problems.append(f"находка прогона {k}: луч check — машинная находка; без решения она живёт в базе "
                            "приложения, а в файле находок бывают только решения человека — уберите её из прогона")
            continue
        extra = sorted(set(f) - set(FINDING_FIELDS))
        if extra:
            problems.append(f"находка прогона {k}: лишние поля {', '.join(extra)} — state и decided ставит слияние")
        rec = {x: f[x] for x in FINDING_FIELDS if x in f}
        if rec.get("audit") != bounds.audit:
            problems.append(f"находка прогона {k}: аудит «{rec.get('audit')}», а прогон — «{bounds.audit}»")
        for path, msg in schema_errors({**rec, "state": "открыта"}, "finding"):
            problems.append(f"находка прогона {k}: {fmt_path(path)}: {msg}")
        if record_key(rec) in keys:
            problems.append(f"находка прогона {k}: ключ code + ref + field повторяется")
        keys.add(record_key(rec))
        run.append(rec)
    if not isinstance(found, list):
        problems.append("находки прогона — список записей")
    if problems:
        raise MergeError(problems)
    res = Merged()
    home, beside = sstr(as_dict(doc).get("map")) or map or ix.map, elements_beside(index, layer, repo)
    keep = []
    for rec in run:
        where = place(rec["ref"], ix, own, "findings")
        if where in ON_PLACE and other_owner(rec["ref"], home, ix, own, beside):
            where = "neighbor"                            # адрес называет другую карту того же метода
        (keep if where in ON_PLACE else res.neighbor if where == "neighbor" else res.report).append(rec)
    lenses = set(bounds.lenses) | {r["lens"] for r in keep}
    refs = None if bounds.refs is None else set(bounds.refs) | {r["ref"] for r in keep}

    def inside(r) -> bool:
        return (isinstance(r, dict) and r.get("audit") == bounds.audit and r.get("lens") in lenses
                and (refs is None or r.get("ref") in refs))

    old = list(as_list(as_dict(doc).get("findings")))
    mine, held, places = {}, set(), {}
    for i, r in enumerate(old):
        places.setdefault(record_key(r), []).append(i)
        if inside(r):
            mine.setdefault(record_key(r), i)
        else:
            held.add(record_key(r))
    twins = [places[key] for key in mine if len(places[key]) > 1]
    if twins:
        raise refusal(name, [f"{record_words(old[at[0]])} повторяется: "
                             + ", ".join(f"findings[{i}] «{old[i]['state']}»" for i in at)
                             + " — прогон её трогает, а какая запись в силе, по файлу не понять: оставьте одну "
                             "(CTX-A01)" for at in twins])
    out, given = list(old), set()
    for rec in keep:
        key = record_key(rec)
        i = mine.get(key)
        if i is None and key in held:
            res.taken.append(rec)                         # ключ занят чужой записью: её не трогаем
            continue
        given.add(key)
        if i is None:
            out.append(ordered({**rec, "state": "открыта"}))
            res.added.append(key)
        elif old[i].get("state") not in SETTLED:
            out[i] = ordered({**old[i], **rec})
            res.updated.append(key)
    drop, shared = set(), []                              # shared — решения общего ряда, чьих элементов нет в карте
    for i, r in enumerate(old):
        if not inside(r):
            continue                                      # вне границ прогона ничего не трогаем
        state, key = r.get("state"), record_key(r)
        owner = other_owner(r.get("ref"), home, ix, own, beside)
        if owner:                                         # запись соседней карты: не трогаем, перенести велит CTX-R01
            res.left.append({"code": key[0], "ref": key[1], "field": key[2], "state": state, "owner": owner})
            continue
        gone = state in SETTLED and place(r.get("ref"), ix, own, "findings") not in ON_PLACE
        if gone and in_row(r["ref"]) and code_of(r["ref"]) == code_of(doc["map"]):
            shared.append(i)
        if gone or (state in LIVE and key not in given):
            drop.add(i)
            res.removed.append(key)
            if gone:
                res.lost.append(r)
    unseen = maps_unseen(index, layer, doc["map"], repo) if shared else []
    if unseen:
        raise MergeError(["индекс не говорит, чьи это решения, и прогон убрал бы их, — слияние не идёт, файл находок "
                          "не тронут: передайте индекс всех карт папки (<метод>.py index --json по ней)",
                          *(f"findings[{i}] ({record_words(old[i])}): решение «{old[i]['state']}», а в индексе этой "
                            "карты такого элемента нет; ряд у карт поверхности общий: элемент удалён или стоит в "
                            f"другой карте ({', '.join(unseen)})" for i in shared)])
    records = [r for i, r in enumerate(out) if i not in drop]
    address = sstr(as_dict(doc).get("map")) or map or ix.map        # map того, что уже есть, слияние не меняет
    if records and not address:
        raise MergeError(["адрес карты нужен новому файлу находок: map индекса или --map"])
    res.doc = {"context": 1, "map": address, "findings": records} if records else None
    return res


def read_doc(path):
    """Документ файла общего контекста или None, если файла нет; не читается, с повтором ключа или << — MergeError."""
    p = Path(path)
    if not p.is_file():
        return None
    data, err, keys = load_context(p)
    if keys:
        raise refusal(p.name, keys)
    if err or not isinstance(data, dict):
        raise MergeError([f"{p.name}: файл {err or 'пуст или не словарь'}"])
    return data


def write_doc(path, doc) -> str:
    """Записать документ или удалить файл, когда записей нет; → что сделано словами. Пишется временный файл со своим
    именем рядом, потом os.replace — файл меняется целиком или никак, чужой .tmp рядом цел. Права файла остаются, у
    ссылки пишется её цель, а удаляется сама ссылка. Не записалось — MergeError, файл находок не тронут."""
    p = Path(path)
    try:
        if doc is None:
            if p.exists() or p.is_symlink():
                p.unlink()
                return "файл удалён: записей не осталось"
            return "файла нет: записей не осталось"
        target = p.resolve() if p.is_symlink() else p
        mode = stat.S_IMODE(target.stat().st_mode) if target.exists() else None
        fd, name = tempfile.mkstemp(dir=target.parent, prefix=f".{target.name}.", suffix=".tmp")
        try:
            with os.fdopen(fd, "w", encoding="utf-8") as f:
                f.write(dump(doc))
            os.chmod(name, mode if mode is not None else 0o666 & ~current_umask())
            os.replace(name, target)
        except BaseException:
            Path(name).unlink(missing_ok=True)
            raise
    except OSError as e:
        raise MergeError([f"{p.name}: не записался — {e.strerror or e}: файл находок не тронут"]) from e
    return "файл записан"


def current_umask() -> int:
    mask = os.umask(0o022)
    os.umask(mask)
    return mask


_LOCK = threading.Lock()                                  # в одном процессе flock не держит потоки — держит этот замок


@contextlib.contextmanager
def folder_lock(folder):
    """Одно слияние в папке за раз: блокировка папки (flock) на чтение, слияние и запись файла находок — два слияния
    подряд не теряют записей друг друга. Без fcntl (Windows) и у папки, которую не открыть, — без блокировки папки."""
    try:
        import fcntl
        fd = os.open(folder, os.O_RDONLY)
    except (ImportError, OSError):
        with _LOCK:
            yield
        return
    try:
        with _LOCK:
            fcntl.flock(fd, fcntl.LOCK_EX)
            try:
                yield
            finally:
                fcntl.flock(fd, fcntl.LOCK_UN)
    finally:
        os.close(fd)


def merge_file(path, found, bounds, index=None, map=None, write=False, repo=None) -> Merged:  # noqa: A002
    """merge для файла находок path (<файл слоя>.findings.yaml): индекс — переданный, дополненный ссылками из файла
    слоя, или тот, что выводится без слоя, — как у check; repo — корень репозитория для ключей индекса по папкам; write
    — записать результат или удалить файл без записей. Файл не читается, с ошибкой схемы или ключей, другой карты
    (CTX-M01) или с повтором записи в границах прогона (CTX-A01), на его месте не файл, файл слоя рядом не годится,
    индекс не подошёл или запись не удалась — MergeError, и он остаётся как был. Слияния в одной папке идут по очереди
    (folder_lock)."""
    p = Path(path)
    if context_kind(p.name) != "findings":
        raise MergeError([f"{p.name}: нужен файл находок — <файл слоя>.findings.yaml"])
    if p.exists() and not p.is_file():
        raise MergeError([f"{p.name}: на месте файла находок не файл — уберите это с его места, потом сливайте"])
    layer = p.parent / layer_name(p.name, "findings")
    with folder_lock(p.parent):
        res = merge(read_doc(p), found, bounds, index, map, layer=layer, repo=repo)
        if write:
            write_doc(p, res.doc)
    return res


# ------------------------------------------------------------------ CLI

def load_index_file(path):
    """Индекс слоя из файла JSON или YAML — по папкам: только он называет папку карты. Повтор ключа — MergeError:
    элементы молча потерялись бы, и слияние приняло бы их за исчезнувшие; << в YAML-индексе разбирается. Индекс по
    файлам карт и одной карты папку не называет — тоже MergeError: функциям их передают вместе с картой."""
    p = Path(path)
    try:
        text = p.read_text(encoding="utf-8")
        data, keys = parse_json(text) if p.suffix == ".json" else parse_yaml(text, merge=True)
    except OSError as e:
        raise UsageError(f"индекс {path} не читается: {e.strerror or e}") from e
    except (ValueError, yaml.YAMLError) as e:
        raise UsageError(f"индекс {path} не разбирается: {e}") from e
    if keys:
        raise MergeError([f"индекс {path} с повтором ключа — по нему решение человека можно потерять: соберите индекс "
                          "заново (<метод>.py index --json)", *keys])
    if not isinstance(data, dict):
        raise UsageError(f"индекс {path} — словарь: {{map, status, elements, links}} одной карты или "
                         "{<файл слоя>: {…}} по файлам карт, как у sim.py index --json")
    shape = index_shape(data)
    if shape:
        raise MergeError([f"индекс {path} с незнакомыми ключами — по нему решение человека можно потерять: соберите "
                          "индекс заново (<метод>.py index --json)", *shape])
    form = index_form(data)
    if form in ("files", "map"):                          # адрес у одноимённой копии тот же, а пути в этих формах нет
        what = "по файлам карт" if form == "files" else "одной карты"
        raise MergeError([f"индекс {path} — {what}: папку карты он не называет, а у одноимённой копии карты адрес и "
                          "файл слоя те же — по такому индексу слияние убрало бы решения человека в чужой папке, а "
                          "check назвал бы её живые элементы исчезнувшими: передайте индекс по папкам — вывод "
                          "<метод>.py index --json, ключ — путь папки от корня репозитория"])
    return data


def index_shape(data) -> list:
    """Незнакомые ключи индекса из файла на любом уровне — строками «путь: что не так»: с опечаткой в ключе индекс
    молча потерял бы элементы, и слияние приняло бы их за исчезнувшие. Пустой индекс и запись без карты называет pick:
    у check — CTX-M02, у слияния — отказ."""
    out = []

    def entry(v, path):
        if not isinstance(v, dict):
            return                                        # не словарь называет pick
        out.extend(f"{fmt_path((*path, k))}: незнакомый ключ «{k}» — в записи карты бывают {', '.join(INDEX_KEYS)}"
                   for k in v if k not in MAP_KEYS)
        for ref, e in as_dict(v.get("elements")).items():
            at = (*path, "elements", ref)
            if not ADDRESS.match(str(ref)):
                out.append(f"{fmt_path(at)}: «{ref}» — не адрес элемента <код>:<вид>:<карта>/<id>")
            out.extend(f"{fmt_path((*at, k))}: незнакомый ключ «{k}» — у элемента бывают {', '.join(ELEMENT_KEYS)}"
                       for k in as_dict(e) if k not in ELEMENT_KEYS)

    def layer_file(name, path) -> bool:
        if str(name).endswith(".yaml") and not is_context_file(name):
            return True
        out.append(f"{fmt_path(path)}: «{name}» — не файл карты <имя>.yaml: в индексе по файлам ключ — файл слоя")
        return False

    form = index_form(data)
    if form == "map":
        entry(data, ())
    for key, v in data.items() if form == "files" else ():
        if layer_file(key, (key,)):
            entry(v, (key,))
    for key, files in data.items() if form == "folders" else ():
        if not isinstance(files, dict):
            out.append(f"{fmt_path((key,))}: запись папки — {_type_word(files)}, а не словарь {{<файл слоя>: …}}")
            continue
        for name, v in files.items():
            if layer_file(name, (key, name)):
                entry(v, (key, name))
    return out


def load_run_file(path):
    """Прогон аудита из JSON. Повтор ключа — MergeError: потерялись бы находки, а с ними — решения «править»."""
    try:
        run, keys = parse_json(Path(path).read_text(encoding="utf-8"))
    except OSError as e:
        raise UsageError(f"прогон {path} не читается: {e.strerror or e}") from e
    except ValueError as e:
        raise UsageError(f"прогон {path} — не JSON: {e}") from e
    if keys:
        raise MergeError([f"прогон {path} с повтором ключа — по нему решение человека можно потерять, поэтому слияние "
                          "не трогает файл находок: исправьте прогон, потом сливайте", *keys])
    if not isinstance(run, dict):
        raise UsageError(f"прогон {path} — словарь {{audit, lenses, refs, findings}}")
    extra = [f"(корень): незнакомый ключ «{k}» — в корне прогона бывают {', '.join(RUN_KEYS)}" for k in run
             if k not in RUN_KEYS]
    extra += [f"findings[{i}]: незнакомый ключ «{k}» — у находки прогона бывают {', '.join(FINDING_FIELDS)}, а state и "
              "decided ставит слияние" for i, f in enumerate(as_list(run.get("findings"))) if isinstance(f, dict)
              for k in f if k not in FINDING_FIELDS]
    if extra:
        raise MergeError([f"прогон {path} с незнакомыми ключами — с опечаткой в refs или lenses границы прогона "
                          "шире, и он убрал бы чужие находки, поэтому слияние не трогает файл находок: исправьте "
                          "прогон, потом сливайте", *extra])
    return run


def collect(args, indexes, repo=None):
    """→ ([(папка, находки)], файлы карт, проверенные без индекса утилиты) по аргументам check."""
    groups, bare = [], []
    for a in args:
        p = Path(a)
        if not p.exists():
            raise UsageError(f"«{a}» не найден: нужен файл слоя, файл общего контекста или папка")
        if p.is_dir():
            for d in sorted({x.parent for x in p.rglob("*.yaml") if x.is_file() and is_context_file(x)}):
                bare += [d / n for n in map_layers(d)] if indexes is None else []
                groups.append((d, check_folder(d, indexes, repo)))
            continue
        k = context_kind(p.name)
        layer = p.parent / layer_name(p.name, k) if k else p
        why = layer_problem(layer)
        if why:
            files = [p] if k else [x for x in context_paths(p).values() if x.is_file()]
            groups.append((p.parent, [Finding("CTX-F01", RULES["CTX-F01"].severity, x.name, why) for x in files]))
        else:
            bare += [layer] if indexes is None else []
            groups.append((p.parent, check(layer, indexes, repo)))
    return groups, bare


def cmd_check(args, index_path, as_json, repo=None) -> int:
    try:
        indexes = load_index_file(index_path) if index_path else None
    except MergeError as e:                               # у check повтор ключа в индексе — ошибка вызова, как не JSON
        raise UsageError("\n  ".join(e.problems)) from e
    groups, bare = collect(args, indexes, repo)
    found = [f for _, items in groups for f in items]
    if as_json:
        print(json.dumps([{"path": show(d / f.file), **asdict(f)} for d, items in groups for f in items],
                         ensure_ascii=False, indent=1))
    else:
        if not groups:
            print("файлов общего контекста нет")
        for d, items in groups:
            print(f"Файлы общего контекста — {show(d)}")
            for f in items:
                print(f"  {SEV_WORD[f.severity]:<14}  {f.file} · {f.message} ({f.code})")
            c = Counter(f.severity for f in items)
            print("  находок нет" if not items else
                  f"  итог: ошибок {c['error']} · предупреждений {c['warning']}")
        if bare:
            names = ", ".join(show(x) for x in bare[:6]) + (" …" if len(bare) > 6 else "")
            print(f"Без индекса утилиты метода: {names} — не сверялись имя карты в map, элементы своего метода и их "
                  "поля, статусы закрытия (CTX-K04); полная проверка — check утилиты метода или --index.")
    return EXIT_FINDINGS if any(f.severity == "error" for f in found) else EXIT_OK


def cmd_merge(path, run_path, map_address, index_path, write, repo=None) -> int:
    try:
        run = load_run_file(run_path)
        index = load_index_file(index_path) if index_path else None
        res = merge_file(path, run.get("findings"), run, index, map_address, write, repo)
    except MergeError as e:
        raise UsageError("слияние не идёт:\n  " + "\n  ".join(e.problems)) from e
    if write:
        print(f"{show(path)}: {'файл записан' if res.doc else 'записей не осталось — файла нет'}")
    elif res.doc:
        print(dump(res.doc), end="")
    print(f"добавлено {len(res.added)} · обновлено {len(res.updated)} · убрано {len(res.removed)} · только в отчёте "
          f"{len(res.report)} · соседней карте {len(res.neighbor) + len(res.left)} · ключ занят {len(res.taken)}"
          + ("" if res.doc else " · файла нет: записей не осталось"), file=sys.stderr)
    for why, recs in (("только в отчёте — элемента нет в этой карте", res.report),
                      ("в файлы соседней карты того же метода — её элемент", res.neighbor),
                      ("ключ занят записью другого аудита, луча вне прогона или решением утилиты", res.taken)):
        for r in recs:
            print(f"  {why}: {r.get('code')} · {r.get('ref')}" + (f" · {r['field']}" if r.get("field") else ""),
                  file=sys.stderr)
    for x in res.left:
        print(f"  оставлена на месте — элемент {x['owner']}, перенесите запись в файл находок той карты (CTX-R01): "
              f"{x['code']} · {x['ref']}" + (f" · {x['field']}" if x["field"] else "") + f" «{x['state']}»",
              file=sys.stderr)
    for r in res.lost:
        print(f"  убрано решение «{r.get('state')}» — элемента нет в этой карте: {r.get('code')} · {r.get('ref')}"
              + (f" · {r['field']}" if r.get("field") else ""), file=sys.stderr)
    return EXIT_OK


def cmd_rules(as_json) -> int:
    if as_json:
        print(json.dumps([{"code": k, "severity": r.severity, "act": r.act, "rule": r.checks, "canon": r.canon}
                          for k, r in RULES.items()], ensure_ascii=False, indent=1))
        return EXIT_OK
    print("| код | тяжесть | что проверяет | канон |")
    print("|---|---|---|---|")
    for k, r in RULES.items():
        print(f"| {k} | {r.severity}{' · решением не закрывают' if r.act else ''} | {r.checks} | {r.canon} |")
    return EXIT_OK


# ------------------------------------------------------------------ selftest

def quiet(fn, *a):
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        rc = fn(*a)
    return rc, out.getvalue(), err.getvalue()


def selftest() -> int:
    problems, seen = [], set()
    expected = yaml.safe_load((FIXTURES / "expected.yaml").read_text(encoding="utf-8"))
    indexes = yaml.safe_load((FIXTURES / "index.yaml").read_text(encoding="utf-8"))

    def compare(label, items, want):
        got = Counter(x.code for x in items)
        want = Counter({k: int(v) for k, v in as_dict(want).items()})
        for code in sorted(set(got) | set(want)):
            if got[code] != want[code]:
                problems.append(f"{label}: {code} — ждём {want[code]}, нашлось {got[code]}")
        for x in items:
            if x.code not in RULES:
                problems.append(f"{label}: код {x.code} вне реестра RULES")
            elif x.severity != RULES[x.code].severity:
                problems.append(f"{label}: {x.code} с тяжестью {x.severity}, а по реестру — {RULES[x.code].severity}")
        seen.update(got)

    # списки модуля — те же, что в схеме, и в том же порядке
    try:
        schema()
    except Exception as e:  # noqa: BLE001 — самопроверка называет любую причину
        print(f"схема не проходит метасхему Draft 2020-12: {e}")
        return EXIT_FINDINGS
    for pointer, values in ENUMS:
        try:
            got = tuple(schema_at(pointer))
        except (KeyError, IndexError, TypeError, ValueError):
            got = None
        if got != tuple(values):
            problems.append(f"схема, {pointer}: в схеме {got}, у модуля {tuple(values)}")
    if tuple(k for k in schema()["properties"] if k not in ("context", "map")) != KINDS:
        problems.append("схема: списки в корне — не те, что виды файлов KINDS")

    with tempfile.TemporaryDirectory(prefix="context-selftest-") as td:
        repo_dir = Path(td) / "repo"                      # корень репозитория фикстур: его передают явно (repo)
        fx = repo_dir / "docs" / "fx"
        shutil.copytree(FIXTURES, fx, ignore=shutil.ignore_patterns("expected.yaml", "index.yaml"))
        for name, text in as_dict(expected.get("unreadable")).items():   # YAML в репозитории читается: битый — здесь
            (fx / name).write_text(text, encoding="utf-8")

        for name, want in as_dict(expected.get("check")).items():
            compare(f"фикстура {name}", check_folder(fx / name, as_dict(indexes.get(name))), want)
        for name, want in as_dict(expected.get("cli")).items():
            compare(f"фикстура {name} без индекса", check_folder(fx / name), want)
        for name, needles in as_dict(expected.get("messages")).items():
            text = "\n".join(f.message for f in check_folder(fx / name, as_dict(indexes.get(name))))
            problems += [f"фикстура {name}: нет сообщения «{s}»" for s in as_list(needles) if s not in text]

        # индекс по папкам: ключ — путь папки от корня репозитория, точно; карты нет — не молча
        two = {"docs/fx/clean": as_dict(indexes.get("clean")), "docs/fx/seeded": as_dict(indexes.get("seeded"))}
        for name in ("clean", "seeded"):
            compare(f"индекс двух папок: {name}", check_folder(fx / name, two, repo_dir),
                    as_dict(expected.get("check")).get(name))
        bare = Counter(x.code for x in check_folder(fx / "broken"))
        compare("индекс двух папок: папки broken в нём нет", check_folder(fx / "broken", two, repo_dir),
                {**bare, "CTX-M02": len(map_layers(fx / "broken"))})
        one = {"map.yaml": as_dict(indexes.get("seeded")).get("map.yaml")}       # файла second.yaml в индексе нет
        want = Counter(x.code for x in check(fx / "seeded" / "map.yaml", one) + check(fx / "seeded" / "second.yaml") +
                       strays(fx / "seeded")) + Counter({"CTX-M02": 1})
        compare("индекс папки без файла второй карты", check_folder(fx / "seeded", one), want)
        for target, idx, why in ((fx / "broken" / "map.findings.yaml", two, "папки нет в индексе"),
                                 (fx / "seeded" / "second.findings.yaml", one, "файла нет в индексе папки")):
            try:
                merge_file(target, [], {"audit": "cross-audit", "lenses": ["fx-goal"]}, index=idx, repo=repo_dir)
                problems.append(f"слияние: {why} — прошло молча")
            except MergeError:
                pass
        try:
            merge_file(fx / "clean" / "map.findings.yaml", [], {"audit": "cross-audit", "lenses": ["fx-business"]},
                       index=two, repo=repo_dir)
        except MergeError as e:
            problems.append(f"слияние: индекс двух папок не нашёл папку clean — {e}")

        # какую папку называет ключ: путь от корня — repo, а без него репозитория модуля, — точно и целиком, у папки вне
        # корня — абсолютный путь; хвост пути и имя папки не подходят
        clean_idx = as_dict(indexes.get("clean"))
        clean_map = as_dict(clean_idx.get("map.yaml"))
        deeper, bare_copy, inner = repo_dir / "copy" / "docs" / "fx" / "clean", \
            Path(td) / "bare" / "docs" / "fx" / "clean", repo_dir / "inner"
        for folder in (deeper, bare_copy, inner / "docs" / "fx" / "clean"):
            shutil.copytree(fx / "clean", folder)
        fit = "docs/fx/clean"
        inside = Path(td).resolve().is_relative_to(REPO.resolve())     # временная папка внутри репозитория модуля?
        no_root = "хвост её пути" if inside else "вне корня репозитория"
        no_absolute = "в индексе нет папки" if inside else "ключа с её абсолютным путём в индексе нет"

        def picks(label, folder, idx, root, words, layer_name="map.yaml"):
            """check даёт CTX-M02 со словами words (None — не даёт), слияние отказывает с ними же, файл тот же."""
            why = " ".join(f.message for f in check(folder / layer_name, idx, root) if f.code == "CTX-M02")
            if (words is None) != (not why) or (words and words not in why):
                problems.append(f"индекс, {label}: CTX-M02 «{why[:200]}», ждём {words or 'без неё'}")
            target = context_paths(folder / layer_name)["findings"]
            was = target.read_bytes() if target.exists() else None
            try:
                merge_file(target, [], {"audit": "cross-audit", "lenses": ["fx-business"]}, index=idx, repo=root)
                said = None
            except MergeError as e:
                said = "\n".join(e.problems)
            if (words is None) != (said is None) or (words and words not in said) or \
                    (target.read_bytes() if target.exists() else None) != was:
                problems.append(f"индекс, {label}: слияние — {said and said[:200]}, ждём {words or 'слияние'}")

        for case in (
                ("голое имя папки", fx / "clean", {"clean": clean_idx}, repo_dir, "«clean» — имя папки"),
                ("путь чужой папки", fx / "clean", {"docs/fx/seeded": clean_idx}, repo_dir,
                 "в индексе нет папки «docs/fx/clean»"),
                ("хвост пути в копии глубже", deeper, {fit: clean_idx}, repo_dir, "«docs/fx/clean» — хвост её пути"),
                ("копия глубже — её путь от корня", deeper, {"copy/docs/fx/clean": clean_idx}, repo_dir, None),
                ("копия глубже — корень она сама", deeper, {fit: clean_idx}, repo_dir / "copy", None),
                ("без repo — корень репозитория модуля", fx / "clean", {fit: clean_idx}, None, no_root),
                ("копия без .git — корень явно", bare_copy, {fit: clean_idx}, Path(td) / "bare", None),
                ("вложенный репозиторий — свой корень", inner / fit, {fit: clean_idx}, inner, None),
                ("вложенный репозиторий — путь от внешнего корня", inner / fit, {"inner/" + fit: clean_idx}, repo_dir,
                 None),
                ("вложенный репозиторий — хвост от внешнего корня", inner / fit, {fit: clean_idx}, repo_dir,
                 "хвост её пути"),
                ("абсолютный ключ без repo", fx / "clean", {str(fx / "clean"): clean_idx}, None, None),
                ("абсолютный ключ другой папки", fx / "clean", {str(deeper): clean_idx}, None, no_absolute),
                ("два ключа одной папки", fx / "clean", {fit: clean_idx, "./" + fit: clean_idx}, repo_dir,
                 "несколько ключей"),
                ("путь и абсолютный путь одной папки", fx / "clean", {fit: clean_idx, str(fx / "clean"): clean_idx},
                 repo_dir, "несколько ключей"),
                ("ключ с ..", fx / "clean", {"docs/fx/../fx/clean": clean_idx}, repo_dir, "в индексе нет папки"),
                ("похожие имена", fx / "clean", {fit + "2": clean_idx, "docs/fx/my-clean": clean_idx}, repo_dir,
                 "в индексе нет папки"),
                ("папка вне корня", fx / "clean", {fit: clean_idx}, Path(td) / "bare", "вне корня репозитория"),
                ("по файлам с ключом не файла", fx / "clean", {"map.yaml": clean_map, "notes": {}}, None,
                 "в индексе нет")):
            picks(*case)
        here = Path.cwd()                                 # текущая папка корнем не служит: ключ от неё не подходит
        os.chdir(repo_dir)
        try:
            picks("без repo из корня фикстур", fx / "clean", {fit: clean_idx}, None, no_root)
        finally:
            os.chdir(here)

        # индекс передан, но пуст, без ключей индекса, без карты или другого метода — CTX-M02 и отказ; без elements
        # элементы не сверяются, это не находка
        for case in (
                ("пустой индекс", fx / "clean", {}, None, "индекс передан, но пуст"),
                ("пустая запись карты", fx / "clean", {"map.yaml": {}}, None, "она пуста"),
                ("map: null", fx / "clean", {"map": None}, None, "нет адреса карты map"),
                ("элементы без карты", fx / "clean", {"elements": {}}, None, "нет адреса карты map"),
                ("запись без ключей индекса", fx / "clean", {"map.yaml": {"x": 1}}, None, "в ней только «x»"),
                ("пустой elements", fx / "clean", {"map.yaml": {**clean_map, "elements": {}}}, None, "elements пуст"),
                ("elements списком", fx / "clean", {"map.yaml": {**clean_map, "elements": []}}, None,
                 "elements — список"),
                ("папка без карт", fx / "clean", {fit: {}}, repo_dir, "нет карт: она пуста"),
                ("индекс списком", fx / "clean", [], None, "индекс — список"),
                ("индекс строкой", fx / "clean", "map.yaml", None, "индекс — строка"),
                ("Index без карты", fx / "clean", Index(elements={"fx:item:demo/1": {}}), None, "нет адреса карты"),
                ("индекс другого метода", fx / "clean", {"map.yaml": {**clean_map, "map": "xpm:map:demo"}}, None,
                 "метода «xpm», а map.yaml — карта метода «fx»"),
                ("запись без elements", fx / "clean", {"map.yaml": {"map": clean_map["map"]}}, None, None)):
            picks(*case)
        bare_map = Path(td) / "no-context"                # файлов общего контекста нет — проверять нечего, и CTX-M02
        bare_map.mkdir()                                  # нет ни у файла карты, ни у папки
        shutil.copyfile(fx / "clean" / "map.yaml", bare_map / "map.yaml")
        for idx_ in ({}, {"clean": clean_idx}):
            got = [f.code for f in check(bare_map / "map.yaml", idx_) + check_folder(bare_map, idx_)]
            if got:
                problems.append(f"карта без файлов общего контекста, индекс {list(idx_)}: находки {got}, ждём ни одной")

        # опечатка в статусе — одна ошибка о статусе: совет убрать resolved или decided стёр бы решение человека
        for kind, state in (("comments", "решён"), ("changes", "подтверждено"), ("findings", "принята")):
            doc = read_doc(fx / "clean" / f"map.{kind}.yaml")
            next(r for r in doc[kind] if r.get("state") == state)["state"] = f"{state}?"
            got = [fmt_path(path) for path, _ in schema_errors(doc)]
            if len(got) != 1 or not got[0].endswith(".state"):
                problems.append(f"опечатка в статусе ({kind}): ошибки {got}, ждём одну — о статусе")

        # повтор ключа и << в файле общего контекста — на любом уровне: check называет путь, ключ и строки и записи
        # такого файла не проверяет, решений из него нет, а read_doc и load_yaml его не отдают
        machine = {"code": "FX-C01", "severity": "info", "ref": "fx:item:demo/1"}
        for n, case in enumerate(as_list(expected.get("keys"))):
            folder, want, kind = Path(td) / f"keys-{n}", as_list(case.get("want")), case["kind"]
            folder.mkdir()
            shutil.copyfile(fx / "clean" / "map.yaml", folder / "map.yaml")
            layer, file = folder / "map.yaml", folder / f"map.{kind}.yaml"
            file.write_text(case["text"], encoding="utf-8")
            found = check(layer, as_dict(indexes.get("clean")))
            got = [f.message for f in found if any(w in f.message for w in ("повторяется", "YAML-слияние",
                                                                              "псевдоним"))]
            label = f"ключи, случай {n + 1} ({kind})"
            if len(got) != len(want) or not all(g.startswith(w) for g, w in zip(got, want)):
                problems.append(f"{label}: находки {got}, ждём {want}")
            if want and (len(found) != len(want) or {f.code for f in found} != {"CTX-SCHEMA"}):
                problems.append(f"{label}: кроме ошибок ключей — {Counter(f.code for f in found)}")
            try:
                read_doc(file)
                said = []
            except MergeError as e:
                said = e.problems[1:]
            if len(said) != len(want) or not all(g.startswith(w) for g, w in zip(said, want)):
                problems.append(f"{label}: read_doc говорит {said}, ждём {want}")
            if (load_yaml(file)[1] is None) is bool(want):
                problems.append(f"{label}: load_yaml файл с ошибкой ключей отдаёт или чистый — нет")
            if kind == "findings" and (len(apply_decisions([machine], layer, "fx.py")[0]) == 1) is not bool(want):
                problems.append(f"{label}: решение из файла {'действует' if want else 'не действует'}")
            if kind == "changes":                         # журнал не прочитан — номера правок у меток не сверяются
                shutil.copyfile(fx / "clean" / "map.marks.yaml", folder / "map.marks.yaml")
                codes = {f.code for f in check(layer, as_dict(indexes.get("clean")))}
                if "CTX-K02" in codes:
                    problems.append(f"{label}: журнал с ошибкой ключей, а у меток — CTX-K02")
        # повтор ключа в файле слоя: утилита читает его как есть и теряет записи — check называет это CTX-F04, а
        # записи об элементах не сверяет: ложного CTX-R01 «уберите решение» у живого элемента нет
        twice = Path(td) / "layer-twice"
        shutil.copytree(fx / "clean", twice)
        with (twice / "map.yaml").open("a", encoding="utf-8") as f:
            f.write("items: []\n")
        lax = {**clean_map, "elements": {k: v for k, v in clean_map["elements"].items() if ":item:" not in k}}
        for label, idx_ in (("по индексу утилиты без потерянных записей", {"map.yaml": lax}), ("без индекса", None)):
            found = check(twice / "map.yaml", idx_)
            compare(f"повтор ключа в файле слоя, {label}", found, {"CTX-F04": 1})
            if not any("ключ «items» повторяется" in f.message for f in found):
                problems.append(f"повтор ключа в файле слоя, {label}: CTX-F04 не называет ключ")
        # утилита уже назвала ошибку файла слоя — CTX-F04 о нём нет, записи об элементах так же не сверены; чужое имя
        # в reported ничего не снимает
        for label, reported, want in (("имя", "map.yaml", {}), ("список путей", [twice / "map.yaml"], {}),
                                      ("чужое имя", {"other.yaml"}, {"CTX-F04": 1}),
                                      ("тот же файл в другой папке", [twice.parent / "other" / "map.yaml"],
                                       {"CTX-F04": 1})):
            for how, idx_ in (("по индексу", {"map.yaml": lax}), ("без индекса", None)):
                compare(f"ошибку файла слоя назвала утилита: {label}, {how}",
                        check(twice / "map.yaml", idx_, reported=reported), want)
        compare("ошибку файла слоя назвала утилита, вся папка", check_folder(twice, reported={"map.yaml"}), {})
        # повтор status: утилита взяла последний, stable, — такому статусу не верят, и ложного CTX-K04 об открытых
        # метках нет; у той же закрытой карты без повтора метки — CTX-K04
        for n, (label, tail, want) in enumerate((("без повтора ключа", "", {"CTX-K04": 2}),
                                                 ("с повтором status", "status: draft\nstatus: stable\n",
                                                  {"CTX-F04": 1}))):
            closed = Path(td) / f"layer-closed-{n}"
            shutil.copytree(fx / "clean", closed)
            with (closed / "map.yaml").open("a", encoding="utf-8") as f:
                f.write(tail)
            compare(f"закрытая карта {label}", check(closed / "map.yaml", {"map.yaml": {**clean_map,
                                                                                       "status": "stable"}}), want)
        if load_yaml(twice / "map.yaml") != (yaml.safe_load((twice / "map.yaml").read_text(encoding="utf-8")), None):
            problems.append("load_yaml: файл слоя с повтором ключа читается не так, как он есть")
        # договор parse_yaml с утилитами: ошибки — ключи и псевдонимы, не читается — YAMLError, пустой — (None, [])
        for label, text, data_, errors_n in (
                ("обычный файл", "a: 1\n", {"a": 1}, 0), ("пустой файл", "", None, 0),
                ("<< с merge", "x: &x {k: 1}\ny: {<<: *x, n: 2}\n", {"x": {"k": 1}, "y": {"k": 1, "n": 2}}, 0),
                ("повтор ключа внутри", "a: {b: 1, b: 2}\n", None, 1), ("цикл псевдонимов", "a: &a [*a]\n", None, 1)):
            data, errors = parse_yaml(text, merge=True)
            if data != data_ or len(errors) != errors_n:
                problems.append(f"parse_yaml, {label}: {data}, ошибок {len(errors)}; ждём {data_} и {errors_n}")
            if any("решение человека" in e for e in errors):
                problems.append(f"parse_yaml, {label}: у файла слоя — слова о решении человека: {errors}")
        if not any("решение человека" in e for e in parse_yaml("a: 1\na: 2\n")[1]):
            problems.append("parse_yaml: у файла общего контекста нет слов о решении человека")
        for label, text in (("синтаксис", "a: [1\n"), ("дата вне календаря", "at: " + "-".join(("2026", "13", "45"))),
                            ("тег, который не строится", "a: !!bool abc\n"), ("вложенность", "a: " + "[" * 3000)):
            try:
                problems.append(f"parse_yaml, {label}: не YAMLError, а {parse_yaml(text, merge=True)}")
            except yaml.YAMLError:
                pass
        # решение по форме, а в файле повтор ключа в другом месте — решений из такого файла нет; без повтора — есть
        dup = Path(td) / "decisions-dup"
        dup.mkdir()
        shutil.copyfile(fx / "clean" / "map.yaml", dup / "map.yaml")
        good = {"audit": "fx.py", "lens": "check", "code": "FX-C01", "ref": "fx:item:demo/1", "severity": "подсказка",
                "title": "т", "risk": "р", "suggestion": "с", "evidence": "э", "at": "2026-11-05T18:05:00+03:00",
                "state": "ложная", "decided": {"by": "аналитик студии", "at": "2026-11-06T10:00:00+03:00", "why": "п"}}
        for head, acts_here in (("", True), ("context: 1\n", False)):
            text = head + dump({"context": 1, "map": "fx:map:demo", "findings": [good]})
            (dup / "map.findings.yaml").write_text(text, encoding="utf-8")
            if (apply_decisions([machine], dup / "map.yaml", "fx.py")[0] == []) is not acts_here:
                problems.append(f"решения: в файле {'с повтором ключа' if head else 'без ошибок'} решение "
                                f"{'действует' if head else 'не действует'}")
        # файл слоя не читается вовсе — у check это не падение, находок нет: причину называет утилита слоя, а её индекс
        # пуст; ложных CTX-R01 тоже нет — ни у меток, ни у правок, хотя без индекса метод карты неизвестен
        for n, (label, text) in enumerate((
                ("дата без кавычек", "fx: 1\nat: " + "-".join(("2026", "02", "30")) + "\n"),
                ("вложенность глубже стека", "fx: 1\nitems: " + "[" * 3000 + "]" * 3000 + "\n"),
                ("тег, который не строится", "fx: 1\nflag: !!bool abc\n"),
                ("пустой файл", ""))):
            folder = Path(td) / f"lax-{n}"
            folder.mkdir()
            (folder / "map.yaml").write_text(text, encoding="utf-8")
            for kind in ("marks", "changes"):
                shutil.copyfile(fx / "clean" / f"map.{kind}.yaml", folder / f"map.{kind}.yaml")
            for idx_ in (None, {"map.yaml": {"map": clean_map["map"]}}):
                try:
                    compare(f"check, файл слоя не читается ({label}), {'с индексом' if idx_ else 'без индекса'}",
                            check(folder / "map.yaml", idx_), {})
                except Exception as e:  # noqa: BLE001 — самопроверка называет любую причину
                    problems.append(f"check, файл слоя не читается ({label}): падает {type(e).__name__}")

        # решения по машинным находкам
        for name, spec in as_dict(expected.get("decisions")).items():
            found, layer = as_list(spec.get("found")), fx / spec.get("layer", f"{name}/map.yaml")
            rules = {"acts": spec["acts"]} if "acts" in spec else {}
            kept, extra = apply_decisions(found, layer, spec.get("tool"), **rules)
            if [f.get("code") for f in kept] != as_list(spec.get("kept")):
                problems.append(f"решения {name}: остаются {[f.get('code') for f in kept]}, ждём {spec.get('kept')}")
            if len({id(f) for f in kept} & {id(f) for f in found}) != len(kept):
                problems.append(f"решения {name}: остаются не те находки, что дала утилита, или одна — дважды")
            compare(f"решения {name}", extra, spec.get("extra"))
            text = " ".join(f.message for f in extra)
            problems += [f"решения {name}: в CTX-A02 нет «{w}»" for w in as_list(spec.get("says")) if w not in text]
        # два решения на одном коде из acts и на ошибке — по CTX-A02 на каждое, сколько бы находок ни было с его ключом;
        # испорченная запись и повтор ключа решением не считаются (CTX-SCHEMA и CTX-A01 называет check), и находка видна
        own_dec = Path(td) / "decisions-own"
        own_dec.mkdir()
        shutil.copyfile(fx / "clean" / "map.yaml", own_dec / "map.yaml")
        stamp = "2026-11-05T18:05:00+03:00"
        rec = {"audit": "fx.py", "lens": "check", "code": "FX-C03", "severity": "подсказка", "title": "т", "risk": "р",
               "suggestion": "с", "evidence": "э", "at": stamp}
        sure = {"by": "аналитик студии", "at": stamp, "why": "проба"}
        hint = [{"code": "FX-C03", "severity": "hint", "ref": f"fx:item:demo/{i}"} for i in (1, 1, 2)]
        error = [{**f, "severity": "error"} for f in hint]
        pair = [{**rec, "ref": "fx:item:demo/1", "state": "принята", "decided": sure},
                {**rec, "ref": "fx:item:demo/2", "state": "ложная", "decided": sure}]
        for label, records, acts, kept_n, a02, found_ in (
                ("два решения, один код из acts", pair, ("FX-C03",), 3, 2, hint),
                ("два решения, без acts", pair, (), 0, 0, hint),
                ("два решения на ошибке", pair, (), 3, 2, error),
                ("решение без decided", [{**rec, "ref": "fx:item:demo/1", "state": "ложная"}], (), 3, 0, hint),
                ("решение с повтором ключа", [{**rec, "ref": "fx:item:demo/1", "state": "ложная", "decided": sure},
                                              {**rec, "ref": "fx:item:demo/1", "state": "принята", "decided": sure}],
                 (), 3, 0, hint)):
            (own_dec / "map.findings.yaml").write_text(dump({"context": 1, "map": "fx:map:demo",
                                                             "findings": records}), encoding="utf-8")
            kept, extra = apply_decisions(found_, own_dec / "map.yaml", "fx.py", acts=acts)
            if len(kept) != kept_n or len(extra) != a02:
                problems.append(f"решения, {label}: осталось {len(kept)}, CTX-A02 {len(extra)}; ждём {kept_n} и {a02}")
        # acts не по форме — ошибка, а не молча без действия: несколько кодов строкой, другой регистр, байты, не
        # коллекция; у словаря — значение не true и не false или ключ не код
        for acts, error_type in (("FX-C03 FX-C04", ValueError), (["fx-c03"], ValueError), ([b"FX-C03"], ValueError),
                                 (["FX-C03", 3], ValueError), (True, TypeError), ({"FX-C03": None}, ValueError),
                                 ({"FX-C03": 1}, ValueError), ({"FX-C03": "true"}, ValueError),
                                 ({"fx-c03": False}, ValueError)):
            try:
                apply_decisions(hint, own_dec / "map.yaml", "fx.py", acts=acts)
                problems.append(f"решения: acts {acts!r} не по форме — прошёл молча")
            except error_type:
                pass
        if apply_decisions(hint, own_dec / "map.yaml", "fx.py", acts=None) != \
                apply_decisions(hint, own_dec / "map.yaml", "fx.py"):
            problems.append("решения: acts=None — не так, как без acts")
        shared = ["x"] * 10                               # документ без файла, общие объекты Python: бомба
        for _ in range(8):
            shared = [shared] * 10
        try:
            merge({"context": 1, "map": "fx:map:demo", "findings": [shared]}, [],
                  {"audit": "cross-audit", "lenses": ["fx-goal"]}, Index.of(as_dict(indexes.get("merge")), "map.yaml"))
            problems.append("слияние документа-бомбы прошло")
        except MergeError as e:
            if "разворачивают документ" not in "\n".join(e.problems):
                problems.append(f"слияние документа-бомбы: не тот отказ — {e}")

        spec = as_dict(as_dict(expected.get("decisions")).get("acts"))       # acts — любая коллекция кодов, словарь —
        codes = as_list(spec.get("acts"))                                    # {код: true или false}
        for acts in (tuple(codes), set(codes), dict.fromkeys(codes, True), (c for c in codes), codes[0]):
            kept, extra = apply_decisions(as_list(spec.get("found")), fx / spec["layer"], spec.get("tool"), acts=acts)
            if len(kept) != len(spec["kept"]) or len(extra) != 1:
                problems.append(f"решения: acts типа {type(acts).__name__} не действует")
        if apply_decisions(as_list(spec.get("found")), fx / spec["layer"], spec.get("tool"),
                           acts=dict.fromkeys(codes, False)) != ([], []):
            problems.append("решения: в acts словарём код с false засчитан")

        # решение на находку CTX-… не действует (act у правил модуля): check решений не читает, а apply_decisions его
        # находок, как они есть, не снимает — у них нет ref
        own = Path(td) / "ctx-decided"
        shutil.copytree(fx / "seeded", own)
        layer, index = own / "map.yaml", as_dict(indexes.get("seeded"))
        was, doc = check(layer, index), read_doc(own / "map.findings.yaml")
        pattern = next(r for r in doc["findings"] if r["state"] == "ложная" and not r.get("field"))
        spots = {record_key(x)[1:] for p in context_paths(layer).values() for recs in read_doc(p).values()
                 for r in as_list(recs) for x in (r, *as_list(r.get("items"))) if record_key(x)[1]}
        doc["findings"] += [{**pattern, "code": code, "ref": ref, **({"field": field} if field else {})}
                            for code in sorted({f.code for f in was}) for ref, field in sorted(spots, key=str)]
        (own / "map.findings.yaml").write_text(dump(doc), encoding="utf-8")
        now = check(layer, index)
        if not was or any(f not in now for f in was) or apply_decisions(now, layer, pattern["audit"]) != (now, []):
            problems.append("решение на код CTX-… сняло находку общей проверки")

        # слияние находок прогона
        mx = fx / "merge"
        merge_index = Index.of(as_dict(indexes.get("merge")), "map.yaml")
        for case in as_list(expected.get("merge")):
            run = json.loads((mx / case["run"]).read_text(encoding="utf-8"))
            before, layer = mx / case.get("before", "map.findings.yaml"), mx / case.get("layer", "map.yaml")
            try:
                res = merge(read_doc(before), run.get("findings"), run, Index.of(as_dict(indexes.get("merge")),
                                                                                 layer.name), layer=layer)
            except MergeError as e:
                problems.append(f"слияние {case['run']}: {e}")
                continue
            want_doc = yaml.safe_load((mx / case["after"]).read_text(encoding="utf-8"))
            if res.doc != want_doc:
                problems.append(f"слияние {case['run']}: документ не тот, что {case['after']}")
            problems += [f"слияние {case['run']}: {fmt_path(p)}: {m}" for p, m in schema_errors(res.doc or {})]
            for k in ("added", "updated", "removed", "report", "neighbor", "taken", "left", "lost"):
                if len(getattr(res, k)) != case.get(k, 0):
                    problems.append(f"слияние {case['run']}: {k} — ждём {case.get(k, 0)}, вышло {len(getattr(res, k))}")
            if "recheck" in case:                         # check по результату слияния — та же мерка места
                before.write_text(dump(res.doc), encoding="utf-8")
                compare(f"check после слияния {case['run']}", check(layer, as_dict(indexes.get("merge"))),
                        case["recheck"])
        base = read_doc(mx / "map.findings.yaml")
        live = next(r for r in base["findings"] if r.get("state") == "открыта")
        lone = {"context": 1, "map": base["map"], "findings": [live]}
        res = merge(lone, [], {"audit": live["audit"], "lenses": [live["lens"]]}, merge_index)
        if res.doc is not None or len(res.removed) != 1:
            problems.append("слияние: открытая находка в границах без находки прогона не ушла или файл остался")
        fresh = {k: v for k, v in live.items() if k in FINDING_FIELDS}
        res = merge(None, [fresh], {"audit": live["audit"], "lenses": [live["lens"]]}, merge_index)
        if not res.doc or res.doc.get("map") != merge_index.map or res.doc["findings"][0].get("state") != "открыта":
            problems.append("слияние: новый файл — без адреса карты из индекса или без state: открыта")
        for bad, why in (({**fresh, "audit": "xpm-audit"}, "другой аудит"), ({**fresh, "title": ""}, "пустой title"),
                         ({**fresh, "state": "открыта"}, "state от прогона"), ({**fresh, "lens": "check"}, "луч check"),
                         ({**fresh, "at": fresh["at"][:5] + "02-30" + fresh["at"][10:]}, "дата вне календаря")):
            try:
                merge(base, [bad], {"audit": live["audit"], "lenses": [live["lens"]]}, merge_index)
                problems.append(f"слияние: находка прогона «{why}» прошла")
            except MergeError:
                pass
        for bounds, why in (({"audit": live["audit"]}, "границы без lenses"),
                            ({"audit": "fx.py", "lenses": ["check"]}, "границы утилиты с лучом check"),
                            ({"audit": live["audit"], "lenses": ["check"]}, "луч check в границах аудита")):
            try:
                merge(base, [], bounds, merge_index)
                problems.append(f"слияние: {why} прошли")
            except MergeError:
                pass
        for form, idx_ in (("по файлам карт", as_dict(indexes.get("merge"))),      # без layer — не молча
                           ("по папкам", {"docs/fx/merge": as_dict(indexes.get("merge"))})):
            try:
                merge(base, [], {"audit": live["audit"], "lenses": [live["lens"]]}, idx_)
                problems.append(f"слияние: индекс {form} без layer прошёл молча")
            except MergeError as e:
                if "передайте layer" not in e.problems[0]:
                    problems.append(f"слияние: индекс {form} без layer — не тот отказ: {e}")

        # CLI: merge с --index и --write; файл без записей удаляется. Индекс из файла — по папкам: ключ — путь папки,
        # здесь абсолютный; индекс по файлам карт (idx) из файла не годится — на нём пробы JSON
        idx, idx_dir = Path(td) / "index.json", Path(td) / "index-dirs.json"
        idx.write_text(json.dumps(as_dict(indexes.get("merge")), ensure_ascii=False), encoding="utf-8")
        idx_dir.write_text(json.dumps({str(d): as_dict(indexes.get("merge")) for d in (
            mx, Path(td) / "cli-lost", Path(td) / "spoiled")}, ensure_ascii=False), encoding="utf-8")
        first = as_list(expected.get("merge"))[0]
        rc, _, err = quiet(cmd_merge, str(mx / "map.findings.yaml"), str(mx / first["run"]), None, str(idx_dir), True)
        if rc != EXIT_OK or read_doc(mx / "map.findings.yaml") != yaml.safe_load((mx / first["after"]).read_text(
                encoding="utf-8")):
            problems.append(f"merge --write: код {rc}, файл не тот, что {first['after']} — {err.strip()}")
        lost_dir = Path(td) / "cli-lost"                  # убранное решение CLI называет в stderr поимённо
        shutil.copytree(FIXTURES / "merge", lost_dir)
        full = next(c for c in as_list(expected.get("merge")) if c.get("lost"))
        rc, _, err = quiet(main, ["merge", str(lost_dir / "map.findings.yaml"), "--run", str(lost_dir / full["run"]),
                                  "--index", str(idx_dir)])
        if rc != EXIT_OK or err.count("убрано решение «") != full["lost"] or "элемента нет в этой карте" not in err:
            problems.append(f"merge: убранные решения не названы в stderr — код {rc}, {err.strip()[:200]}")
        empty = Path(td) / "empty.json"
        lenses = sorted({r["lens"] for r in base["findings"] if r.get("audit") == live["audit"]})
        empty.write_text(json.dumps({"audit": live["audit"], "lenses": lenses, "findings": []}), encoding="utf-8")
        solo = mx / "solo.findings.yaml"
        shutil.copyfile(mx / "map.yaml", mx / "solo.yaml")
        solo.write_text(dump(lone), encoding="utf-8")
        rc, _, _ = quiet(cmd_merge, str(solo), str(empty), None, None, True)
        if rc != EXIT_OK or solo.exists():
            problems.append("merge --write: файл без записей не удалён")

        tool_run = Path(td) / "tool-run.json"              # пустой прогон от имени утилиты: CLI — код 2, файл цел
        tool_run.write_text(json.dumps({"audit": "fx.py", "lenses": ["check"], "findings": []}), encoding="utf-8")
        held = (mx / "map.findings.yaml").read_text(encoding="utf-8")
        rc, _, err = quiet(main, ["merge", str(mx / "map.findings.yaml"), "--run", str(tool_run), "--write"])
        if rc != EXIT_USAGE or (mx / "map.findings.yaml").read_text(encoding="utf-8") != held:
            problems.append(f"merge --run от имени утилиты: код {rc}, ждём 2 и нетронутый файл — {err.strip()[:160]}")

        # испорченный файл находок: отказ, файл побайтно тот же; без файла — тот же отказ, документ не изменён
        spot = Path(td) / "spoiled"
        spot.mkdir()
        shutil.copyfile(mx / "map.yaml", spot / "map.yaml")
        target, again_run = spot / "map.findings.yaml", spot / "run.json"
        k = next(i for i, r in enumerate(base["findings"])
                 if r["audit"] == live["audit"] and r["state"] == "принята")
        done = base["findings"][k]                        # решение человека, которое слияние не вправе потерять
        again = {x: done[x] for x in FINDING_FIELDS if x in done}
        edges, twin = {"audit": done["audit"], "lenses": [done["lens"]]}, {**again, "state": "открыта"}
        again_run.write_text(json.dumps({**edges, "findings": [again]}, ensure_ascii=False), encoding="utf-8")

        def changed(change):
            doc = copy.deepcopy(base)
            change(doc["findings"], doc)
            return doc

        refused = (
            ("опечатка в state", changed(lambda fs, d: fs[k].update(state="принято")),
             (f"findings[{k}].state ({record_words(done)})", "«принята»")),
            ("нет обязательного поля", changed(lambda fs, d: fs[k].pop("evidence")),
             (f"findings[{k}] ({record_words(done)})", "«evidence»")),
            ("решение без why", changed(lambda fs, d: fs[k]["decided"].pop("why")),
             (f"findings[{k}].decided ({record_words(done)})", "«why»")),
            ("чужое поле записи", changed(lambda fs, d: fs[k].update(note="н")), (record_words(done), "«note»")),
            ("опечатка в корне", changed(lambda fs, d: d.update(findngs=d.pop("findings"))), ("«findngs»",)),
            ("дата вне календаря", changed(lambda fs, d: fs[k].update(at=done["at"][:5] + "02-30" + done["at"][10:])),
             (f"findings[{k}].at ({record_words(done)})", "такой даты или времени нет")),
            ("другая версия формата", changed(lambda fs, d: d.update(context=2)), ("формат 2",)),
            ("findings не списком", changed(lambda fs, d: d.update(findings={})), ("нужен тип «список»",)),
            ("запись не словарём", changed(lambda fs, d: fs.append("н")), ("нужен тип «словарь»",)),
            ("список другого вида", read_doc(fx / "clean" / "map.marks.yaml"), ("список marks вместо findings",)),
            ("повтор ключа: решение раньше", changed(lambda fs, d: fs.insert(k + 1, twin)),
             ("CTX-A01", record_words(done), f"findings[{k}] «принята», findings[{k + 1}] «открыта»")),
            ("повтор ключа: решение позже", changed(lambda fs, d: fs.insert(k, twin)),
             ("CTX-A01", record_words(done), f"findings[{k}] «открыта», findings[{k + 1}] «принята»")),
            ("повтор ключа: решение — луча вне прогона", changed(lambda fs, d: (fs[k].update(lens="fx-old"),
                                                                                fs.append(twin))), ("CTX-A01",)),
        )

        def refuses(label, doc, words, index=merge_index, given=None):
            """merge_file и CLI отказывают словами words, файл побайтно тот же; документ без файла — тоже отказ, и он не
            изменён. doc строкой — текст файла: ошибка ключей видна только в нём."""
            target.write_text(doc if isinstance(doc, str) else "# шапка файла\n" + dump(doc), encoding="utf-8")
            was = target.read_bytes()
            try:
                merge_file(target, [again], edges, index, given, write=True)
                text = "слияние прошло"
            except MergeError as e:
                text = "\n".join(e.problems)
            more = (["--index", str(idx_dir)] if index else []) + (["--map", given] if given else [])
            rc, out, err = quiet(main, ["merge", str(target), "--run", str(again_run), "--write", *more])
            for where, said in (("merge_file", text), ("CLI", err)):
                lost = [w for w in ("исправьте файл, потом сливайте", *words) if w not in said]
                if lost:
                    problems.append(f"отказ слияния, {label}, {where}: нет {lost} — {said[:200]}")
            if rc != EXIT_USAGE or out:
                problems.append(f"отказ слияния, {label}: CLI — код {rc}, ждём 2 и пустой stdout")
            if target.read_bytes() != was or len(list(spot.iterdir())) != 3:
                problems.append(f"отказ слияния, {label}: файл изменился или рядом остался временный")
            if isinstance(doc, str) or not (index or given):      # без файла, индекса и map сверить карту не с чем
                return
            same = copy.deepcopy(doc)
            try:
                merge(doc, [again], edges, index, given)
                problems.append(f"отказ слияния, {label}: документ без файла слился")
            except MergeError as e:
                if "исправьте документ, потом сливайте" not in e.problems[0] or doc != same:
                    problems.append(f"отказ слияния, {label}: без файла — не те слова или документ изменён")

        for case in refused:
            refuses(*case)
        for n, case in enumerate(as_list(expected.get("keys"))):
            if case["kind"] == "findings" and case.get("want"):
                refuses(f"ключи, случай {n + 1}", case["text"], case["want"])

        # файл другой карты (CTX-M01): отказ по индексу, по параметру map и по методу файла слоя
        own, other_address = base["map"], "fx:map:other"
        moved = changed(lambda fs, d: (d.update(map=other_address),
                                       [r.update(ref=r["ref"].replace(":demo", ":other")) for r in fs]))
        refuses("другая карта, индекс", moved, (f"в map стоит «{other_address}»", f"для карты «{own}» (по индексу)",
                                               "перенесите файл к его карте", "измените map и адреса записей",
                                               "CTX-M01"))
        refuses("другая карта, параметр map", base,
                (f"в map стоит «{own}»", f"карты «{other_address}» (параметр map)"), None, other_address)
        refuses("другая карта, и индекс, и map", changed(lambda fs, d: d.update(map="fx:map:third")),
                (f"для карты «{own}» (по индексу) и для карты «{other_address}» (параметр map)",), merge_index,
                other_address)
        refuses("карта другого метода, без индекса", changed(lambda fs, d: d.update(map="xpm:map:demo")),
                ("для карты метода «fx» (по файлу слоя)",), None)
        # запись у элемента соседней карты того же метода слияние не трогает, в любом состоянии: она на месте и в left
        # со словами, чья это карта, а перенести её велит CTX-R01; файл слияние не трогает только в этих записях
        near = "fx:item:other/7"
        for state in FINDING_STATE:
            rec = {**again, "ref": near, "state": state, **({"decided": done["decided"]} if state in DECIDED else {})}
            doc = changed(lambda fs, d, rec=rec: fs.append(rec))
            same = copy.deepcopy(doc)
            try:
                res = merge(doc, [], edges, merge_index)
            except MergeError as e:
                problems.append(f"слияние при записи «{state}» у соседней карты отказало: {e}")
                continue
            if rec not in as_list(as_dict(res.doc).get("findings")) or [x["ref"] for x in res.left] != [near] or \
                    res.left[0]["owner"] != f"карты «{other_address}»" or res.left[0]["state"] != state or doc != same:
                problems.append(f"запись «{state}» у соседней карты: не на месте или не в left — {res.left}")
        target.write_text(dump(changed(lambda fs, d: fs[k].update(ref=near))), encoding="utf-8")
        rc, out, err = quiet(main, ["merge", str(target), "--run", str(again_run), "--index", str(idx_dir), "--write"])
        said = all(w in err for w in ("соседней карте 1", "оставлена на месте", "CTX-R01"))
        if rc != EXIT_OK or not said or \
                not any(r.get("ref") == near and r.get("state") == done["state"] for r in read_doc(target)["findings"]):
            problems.append(f"CLI: запись у соседней карты — код {rc}, ждём 0, на месте и в счётчике — {err[:240]}")
        if not any(f.code == "CTX-R01" and near in f.message for f in check(spot / "map.yaml", merge_index)):
            problems.append("check: запись у соседней карты — без CTX-R01, а перенести её велит он")
        for n, spec in enumerate(as_list(expected.get("owners"))):
            index = {f: {**d, "elements": dict.fromkeys(d["elements"], {})} for f, d in spec["index"].items()}
            for k, case in enumerate(spec["cases"]):
                folder, says = Path(td) / f"owners-{n}-{k}", case.get("says")
                folder.mkdir()
                for name, d in index.items():             # связи карты — и в файле слоя: без индекса их берут оттуда
                    (folder / name).write_text(dump({code_of(d["map"]): 1, "refs": [
                        {"ref": x} for x in as_list(d.get("links"))]}), encoding="utf-8")
                layer = folder / case["file"]
                file, m = context_paths(layer)["findings"], index[case["file"]]["map"]
                for state, known in ((s, x) for s in SETTLED for x in (index, None)):
                    want = case.get("outcome") or "left"  # left — запись соседней карты на месте
                    want = want if known else case.get("bare", want)
                    label = f"чей элемент {case['ref']} в {m}, «{state}», {'с индексом' if known else 'без индекса'}"
                    text = dump({"context": 1, "map": m, "findings": [{**again, "ref": case["ref"], "state": state,
                                                                       "decided": done["decided"]}]})
                    file.write_text(text, encoding="utf-8")
                    flagged = any(f.code == "CTX-R01" for f in check(layer, known))
                    try:
                        res = merge_file(file, [], edges, known, write=True)
                        here = file.exists() and read_doc(file)["findings"][0]["state"] == state
                        got = ("left" if res.left else "kept") if here else "gone"
                        if got == "left" and says and says not in res.left[0]["owner"]:
                            got = f"left, а владелец «{res.left[0]['owner']}»"
                    except MergeError as e:
                        got = f"отказ: {e}"
                    if got != want:
                        problems.append(f"{label}: {got}, ждём {want}")
                    if flagged is (want == "kept"):
                        problems.append(f"{label}: check {'называет' if flagged else 'не называет'} её CTX-R01, а "
                                        f"исход слияния — {want}")

        # карта не названа — сверять не с чем; названа своя — слияние идёт; map в файле оно не меняет
        for label, doc, index, given in (("ни индекса, ни map", moved, None, None),
                                         ("свои индекс и map", base, merge_index, own)):
            target.write_text(dump(doc), encoding="utf-8")
            try:
                merge_file(target, [again], edges, index, given, write=True)
                if read_doc(target)["map"] != doc["map"]:
                    problems.append(f"слияние, {label}: map в файле изменился")
            except MergeError as e:
                problems.append(f"слияние, {label}: ложный отказ — {e}")
        for text, words in (("context: 1\nfindings: [\n", "не читается как YAML"), ("- 1\n", "не словарь"),
                            ("", "пуст")):
            target.write_text(text, encoding="utf-8")
            rc, _, err = quiet(main, ["merge", str(target), "--run", str(again_run), "--write"])
            if rc != EXIT_USAGE or words not in err or target.read_text(encoding="utf-8") != text:
                problems.append(f"отказ слияния, файл {text!r}: код {rc}, ждём 2, «{words}» и тот же файл — "
                                f"{err.strip()[:160]}")
        for doc in ({}, [], [1], "текст"):
            try:
                merge(doc, [again], edges, merge_index)
                problems.append(f"отказ слияния: документ {doc!r} слился")
            except MergeError:
                pass

        # находки проверки не про схему слиянию не мешают: исчезнувший элемент (CTX-R01) оно и чинит, а повтора ключа
        # вне границ прогона не касается
        def codes_now():
            return {f.code for f in check(spot / "map.yaml", merge_index)}

        other = next(r for r in base["findings"] if r["audit"] == done["audit"] and r["lens"] != done["lens"])
        for label, doc, code, left in (("CTX-R01", base, "CTX-R01", set()),
                                       ("повтор ключа вне границ", changed(lambda fs, d: fs.append(dict(other))),
                                        "CTX-A01", {"CTX-A01"})):
            target.write_text(dump(doc), encoding="utf-8")
            if code not in codes_now() or "CTX-SCHEMA" in codes_now():
                problems.append(f"слияние при {label}: до него проверка даёт {sorted(codes_now())}")
            try:
                merge_file(target, [again], edges, merge_index, write=True)
            except MergeError as e:
                problems.append(f"слияние при {label} отказало: {e}")
                continue
            now = read_doc(target)["findings"]
            if codes_now() != left or done not in now or now.count(other) != doc["findings"].count(other):
                problems.append(f"слияние при {label}: после него {sorted(codes_now())}, ждём {sorted(left)}, а "
                                "решение и записи вне границ — на месте")
        # файла нет — слияние заводит его: адрес карты — из индекса или тот же в map; map другой карты, не по форме
        # или другого метода — отказ, файл не заводится
        for given, index, made in ((None, merge_index, True), (merge_index.map, merge_index, True),
                                   (other_address, merge_index, False), ("demo", merge_index, False),
                                   ("xpm:map:demo", None, False), ("fx:map:demo", None, True)):
            if target.exists():
                target.unlink()
            try:
                merge_file(target, [again], edges, index, given, write=True)
                ok = made and read_doc(target) == {"context": 1, "map": given or merge_index.map, "findings": [twin]}
            except MergeError as e:
                ok = not made and "(CTX-M01)" in e.problems[0] and not target.exists()
            if not ok or (made and not target.exists()):
                problems.append(f"слияние в новый файл с map {given!r}: ждём {'новый файл' if made else 'отказ'}")

        # общий ряд карт поверхности: истории нет в индексе одной карты, а рядом другая карта, которой в индексе нет, —
        # удалена история или стоит там, не понять, и слияние отказывает; с индексом всех карт удалённая уходит
        one = {"map": "sim:map:clinic.web", "elements": {"sim:story:clinic.web/РИ-1": {}}}
        two = {"map": "sim:map:clinic.web/detail", "elements": {"sim:story:clinic.web/РИ-5": {}}}
        lone_map, both, pair_index = Path(td) / "row-one", Path(td) / "row-two", {"story-map.yaml": one,
                                                                                 "story-map.detail.yaml": two}
        for folder, names in ((lone_map, ["story-map.yaml"]), (both, pair_index)):
            folder.mkdir()
            for name in names:
                (folder / name).write_text("sim: 1\n", encoding="utf-8")
            (folder / "ia.yaml").write_text("ia: 2\n", encoding="utf-8")
        row = "sim:story:clinic.web/РИ-9"
        for label, ref, lens, layer, index, refused_ in (
                ("индекс одной карты, основная", row, None, both / "story-map.yaml", one, True),
                ("индекс одной карты, вторая", row, None, both / "story-map.detail.yaml", two, True),
                ("индекс одной карты, форма", row + ".Р1", None, both / "story-map.yaml", Index.of(one), True),
                ("индекс без второй карты", row, None, both / "story-map.yaml", {"story-map.yaml": one}, True),
                ("индекс всех карт", row, None, both / "story-map.yaml", pair_index, False),
                ("карта на поверхности одна", row, None, lone_map / "story-map.yaml", one, False),
                ("не общий ряд — этап", "sim:stage:clinic.web/Э-9", None, both / "story-map.yaml", one, False),
                ("вне границ прогона", row, "fx-old", both / "story-map.yaml", one, False),
                ("без файла слоя, вторая", row, None, None, two, True),
                ("без файла слоя, основная", row, None, None, one, False)):
            kind = "realization" if ".Р" in ref else "story"
            ref = ref.replace("sim:story", f"sim:{kind}")
            m = (two if index is two else one)["map"]
            doc = {"context": 1, "map": m, "findings": [{**again, "ref": ref, "lens": lens or done["lens"],
                                                         "state": "принята", "decided": done["decided"]}]}
            same = copy.deepcopy(doc)
            try:
                res = merge(doc, [], edges, index, layer=layer)
                got = len(res.removed) == (0 if lens else 1) and "слилось"
            except MergeError as e:
                got = "передайте индекс всех карт папки" in e.problems[0] and "findings[0]" in e.problems[1] and "отказ"
            if got != ("отказ" if refused_ else "слилось") or doc != same:
                problems.append(f"общий ряд, {label}: {got or 'не то'}, ждём {'отказ' if refused_ else 'слияние'}")
        # общий ряд — у карт своего метода: решение у истории КРИ, на которую карта другого метода не ссылается, уходит
        # как у исчезнувшей записи, и отказа нет, даже когда рядом карта, которой в индексе нет
        alien = Path(td) / "row-alien"
        alien.mkdir()
        for name in ("map.yaml", "second.yaml"):
            (alien / name).write_text("fx: 1\n", encoding="utf-8")
        doc = {"context": 1, "map": "fx:map:demo", "findings": [{**again, "ref": row, "state": "принята",
                                                                "decided": done["decided"]}]}
        try:
            res = merge(doc, [], edges, {"map": "fx:map:demo", "elements": {"fx:item:demo/1": {}}},
                        layer=alien / "map.yaml")
            if len(res.lost) != 1:
                problems.append(f"общий ряд, история КРИ у карты другого метода: убрано решений {len(res.lost)}, "
                                "ждём 1")
        except MergeError as e:
            problems.append(f"общий ряд, история КРИ у карты другого метода: отказ — {e}")

        # файл слоя не годится — слияние не идёт, файл находок побайтно тот же; карта в порядке — слияние идёт
        for n, (label, name, text, words) in enumerate((
                ("файла слоя нет", "map.yaml", None, "файла нет"),
                ("синтаксис", "map.yaml", "fx: 1\nitems: [\n", "не читается как YAML"),
                ("метки конфликта git", "map.yaml", "fx: 1\n<<<<<<< HEAD\nitems: []\n=======\nitems: [1]\n>>>>>>> в\n",
                 "метки конфликта git (строка 2)"),
                ("пустой файл", "map.yaml", "", "пуст или не словарь"),
                ("список вместо карты", "map.yaml", "- fx: 1\n", "пуст или не словарь"),
                ("без ключа версии", "map.yaml", "name: Карта\n", "нет ключа версии"),
                ("дата без кавычек", "map.yaml", "fx: 1\nat: " + "-".join(("2026", "02", "30")) + "\n",
                 "дата или число без кавычек"),
                ("не в UTF-8", "map.yaml", b"fx: 1\nname: \xff\n", "не в UTF-8"),
                ("дополнение слоя", "ia.yaml", "ia: 2\n", "дополнение слоя"),
                ("подготовка", "prep.yaml", "fx-prep: 1\n", "подготовка к сессии"),
                ("повтор ключа коллекции", "map.yaml", "fx: 1\nitems: [{id: 1}]\nitems: []\n",
                 "(корень): ключ «items» повторяется (строки 2 и 3)"),
                ("повтор ключа в записи", "map.yaml", "fx: 1\nitems:\n  - {id: 1, name: а, name: б}\n",
                 "items[0]: ключ «name» повторяется"),
                ("цикл псевдонимов", "map.yaml", "fx: 1\nitems: &a [*a]\n", "цикл псевдонимов"),
                ("бомба псевдонимов", "map.yaml", "fx: 1\nitems:\n" + "".join(
                    f"  - &l{k} [" + ", ".join([f"*l{k - 1}"] * 10) + "]\n" if k else "  - &l0 [1, 1, 1, 1, 1]\n"
                    for k in range(8)), "разворачивают документ"),
                ("вложенность глубже стека", "map.yaml", "fx: 1\nitems: " + "[" * 3000 + "]" * 3000 + "\n",
                 "вложенность глубже"),
                ("значение с тегом, которое не строится", "map.yaml", "fx: 1\nflag: !!bool abc\n", "не строится"),
                ("<< в слое разбирается", "map.yaml", "fx: 1\nbase: &b {name: а}\nitems:\n  - {<<: *b, id: 1}\n", None),
                ("карта в порядке", "map.yaml", "fx: 1\n", None)), 1):
            folder = Path(td) / f"layer-{n}"
            folder.mkdir()
            if isinstance(text, bytes):
                (folder / name).write_bytes(text)
            elif text is not None:
                (folder / name).write_text(text, encoding="utf-8")
            target_l = context_paths(folder / name)["findings"]
            target_l.write_text("# шапка файла\n" + dump(base), encoding="utf-8")
            was = target_l.read_bytes()
            try:
                merge_file(target_l, [again], edges, merge_index, write=True)
                said = None
            except MergeError as e:
                said = "\n".join(e.problems)
            rc, out, err = quiet(main, ["merge", str(target_l), "--run", str(again_run), "--write"])
            if words is None and (said is not None or rc != EXIT_OK):
                problems.append(f"файл слоя, {label}: ложный отказ — {said or err}")
            elif words is not None and (said is None or words not in said or "файл находок не тронут" not in said or
                                        rc != EXIT_USAGE or words not in err or target_l.read_bytes() != was):
                problems.append(f"файл слоя, {label}: слияние — {(said or 'прошло')[:200]}, CLI — код {rc}; ждём отказ "
                                f"«{words}» и тот же файл")

        # повтор ключа в JSON: в прогоне и индексе — отказ слияния, файл побайтно тот же; в индексе у check и в схеме —
        # ошибка вызова; одинаковые ключи разных объектов — не повтор
        good, index_text = again_run.read_text(encoding="utf-8"), idx.read_text(encoding="utf-8")
        for text in (good, index_text, SCHEMA.read_text(encoding="utf-8")):
            if parse_json(text) != (json.loads(text), []):
                problems.append(f"parse_json читает не так, как json.loads: {text[:60]}")
        target.write_text(dump(base), encoding="utf-8")
        was = target.read_bytes()
        bad_run, bad_index = Path(td) / "bad-run.json", Path(td) / "bad-index.json"
        first_item = '"fx:item:demo/1":'
        twice_item = f'{first_item} {{}}, {first_item}'
        for label, run_text, idx_text, words in (
                ("findings в корне прогона", good[:-1] + ', "findings": []}', None,
                 "(корень): ключ «findings» повторяется"),
                ("два lenses", good[:-1] + ', "lenses": ["fx-goal", "fx-other"]}', None,
                 "(корень): ключ «lenses» повторяется"),
                ("два refs, второй null", good[:-1] + ', "refs": ["fx:item:demo/1"], "refs": null}', None,
                 "(корень): ключ «refs» повторяется"),
                ("lens в находке прогона", good.replace('"lens":', '"lens": "x", "lens":', 1), None,
                 "findings[0]: ключ «lens» повторяется"),
                ("то же значение на глубине", good[:-1] + ', "x": [{"y": {"z": 1, "z": 1}}]}', None,
                 "x[0].y: ключ «z» повторяется"),
                ("опечатка в refs", good[:-1] + ', "ref": ["fx:item:demo/1"]}', None,
                 "(корень): незнакомый ключ «ref»"),
                ("незнакомый ключ находки прогона", good.replace('"lens":', '"lenz": "x", "lens":', 1), None,
                 "findings[0]: незнакомый ключ «lenz»"),
                ("карта в корне индекса", None, index_text[:-1] + ', "map.yaml": {}}',
                 "(корень): ключ «map.yaml» повторяется"),
                ("два elements", None, index_text.replace('"elements":', '"elements": {}, "elements":', 1),
                 "map.yaml: ключ «elements» повторяется"),
                ("элемент в индексе", None, index_text.replace(first_item, twice_item, 1),
                 "map.yaml.elements: ключ «fx:item:demo/1» повторяется"),
                ("поле элемента в индексе", None, index_text.replace('{"fields":', '{"fields": [], "fields":', 1),
                 "map.yaml.elements.fx:item:demo/1: ключ «fields» повторяется"),
                ("опечатка в записи индекса", None, index_text.replace('"elements":', '"elemnts": {}, "elements":', 1),
                 "map.yaml.elemnts: незнакомый ключ «elemnts»"),
                ("опечатка в элементе индекса", None, index_text.replace('{"fields":', '{"fieldz": [], "fields":', 1),
                 "map.yaml.elements.fx:item:demo/1.fieldz: незнакомый ключ «fieldz»"),
                ("индекс смешанной формы", None, index_text[:-1] + ', "map": "fx:map:demo"}',
                 "map.yaml: незнакомый ключ «map.yaml»"),
                ("адрес элемента не по форме", None, index_text.replace(first_item, '"demo/1":', 1),
                 "«demo/1» — не адрес элемента"),
                ("файл общего контекста ключом", None, index_text.replace('"scope.yaml":', '"scope.findings.yaml":', 1),
                 "«scope.findings.yaml» — не файл карты")):
            bad_run.write_text(run_text or good, encoding="utf-8")
            bad_index.write_text(idx_text or index_text, encoding="utf-8")
            rc, out, err = quiet(main, ["merge", str(target), "--run", str(bad_run), "--index", str(bad_index),
                                        "--write"])
            if rc != EXIT_USAGE or out or "слияние не идёт" not in err or words not in err or \
                    target.read_bytes() != was:
                problems.append(f"JSON прогона и индекса, {label}: код {rc}, ждём 2, «{words}» и тот же файл — "
                                f"{err[:200]}")
            if idx_text:
                rc, out, err = quiet(main, ["check", str(spot), "--index", str(bad_index)])
                if rc != EXIT_USAGE or out or words not in err:
                    problems.append(f"JSON индекса, {label}: check — код {rc}, ждём 2 — {err[:160]}")
        merge_part = as_dict(as_dict(indexes.get("merge")).get("map.yaml"))   # пустой elements — CTX-M02 и отказ
        bad_index.write_text(json.dumps({str(spot): {"map.yaml": {**merge_part, "elements": {}}}}, ensure_ascii=False),
                             encoding="utf-8")
        rc, out, err = quiet(main, ["merge", str(target), "--run", str(again_run), "--index", str(bad_index),
                                    "--write"])
        rc_check, out_check, _ = quiet(main, ["check", str(spot), "--index", str(bad_index)])
        if rc != EXIT_USAGE or "elements пуст" not in err or target.read_bytes() != was or \
                rc_check != EXIT_FINDINGS or "elements пуст" not in out_check or "CTX-M02" not in out_check:
            problems.append(f"пустой elements: merge — код {rc}, check — код {rc_check}; ждём 2 и 1 с CTX-M02")
        # индекс из файла по файлам карт или одной карты папку не называет: у одноимённой копии и у другой карты с тем
        # же файлом слоя слияние убрало бы решения — merge и check отказывают с кодом 2, файл находок тот же
        one_map = Path(td) / "index-one.json"
        one_map.write_text(json.dumps(merge_part, ensure_ascii=False), encoding="utf-8")
        for form, path_ in (("по файлам карт", idx), ("одной карты", one_map)):
            rc, out, err = quiet(main, ["merge", str(target), "--run", str(again_run), "--index", str(path_),
                                        "--write"])
            rc_check, out_check, err_check = quiet(main, ["check", str(spot), "--index", str(path_)])
            said = f"— {form}: папку карты он не называет"
            if rc != EXIT_USAGE or out or said not in err or target.read_bytes() != was or rc_check != EXIT_USAGE or \
                    out_check or said not in err_check:
                problems.append(f"индекс из файла {form}: merge — код {rc}, check — код {rc_check}; ждём 2, «{said}» "
                                f"и тот же файл — {(err + err_check)[:200]}")

        # CLI: --repo — корень для ключей индекса по папкам; без индекса check пишет об этом строку, с пустым — CTX-M02
        folders_idx, empty_json, run_file = (Path(td) / x for x in ("index-folders.json", "index-empty.json",
                                                                     "run-business.json"))
        folders_idx.write_text(json.dumps({fit: clean_idx}, ensure_ascii=False), encoding="utf-8")
        absolute_idx = Path(td) / "index-absolute.json"
        absolute_idx.write_text(json.dumps({str(bare_copy): clean_idx}, ensure_ascii=False), encoding="utf-8")
        empty_json.write_text("{}", encoding="utf-8")
        run_file.write_text(json.dumps({"audit": "cross-audit", "lenses": ["fx-business"], "findings": []}),
                            encoding="utf-8")
        bare_root, findings_copy = str(Path(td) / "bare"), str(bare_copy / "map.findings.yaml")
        for label, args, rc_want, words, absent in (
                ("check без --repo", ["check", str(bare_copy), "--index", str(folders_idx)], EXIT_FINDINGS,
                 no_root, None),
                ("check с --repo", ["check", str(bare_copy), "--index", str(folders_idx), "--repo", bare_root],
                 EXIT_OK, "находок нет", "CTX-M02"),
                ("merge без --repo", ["merge", findings_copy, "--run", str(run_file), "--index", str(folders_idx)],
                 EXIT_USAGE, no_root, None),
                ("merge с --repo", ["merge", findings_copy, "--run", str(run_file), "--index", str(folders_idx),
                                    "--repo", bare_root], EXIT_OK, "добавлено 0", None),
                ("merge с абсолютным ключом без --repo", ["merge", findings_copy, "--run", str(run_file), "--index",
                                                          str(absolute_idx)], EXIT_OK, "добавлено 0", None),
                ("--repo без папки", ["check", str(bare_copy), "--repo", str(Path(td) / "нет")], EXIT_USAGE,
                 "папки нет", None),
                ("check с пустым индексом", ["check", str(fx / "clean"), "--index", str(empty_json)], EXIT_FINDINGS,
                 "индекс передан, но пуст", "Без индекса утилиты метода"),
                ("check без индекса", ["check", str(fx / "clean")], EXIT_OK, "Без индекса утилиты метода", "CTX-M02"),
                ("check файла карты с индексом", ["check", str(fx / "clean" / "map.yaml"), "--index", str(folders_idx),
                                                  "--repo", str(repo_dir)], EXIT_OK, "находок нет",
                 "Без индекса утилиты метода")):
            rc, out, err = quiet(main, args)
            if rc != rc_want or words not in out + err or (absent and absent in out + err):
                without = f" без «{absent}»" if absent else ""
                problems.append(f"CLI, {label}: код {rc}, ждём {rc_want} и «{words}»{without} — {(out + err)[:200]}")
        for name, text, words in (("index.yaml", "map: fx:map:demo\nmap: fx:map:demo\n", "(корень): ключ «map»"),
                                  ("schema.json", '{"$defs": {"a": {}, "a": 1}}', "$defs: ключ «a»")):
            f = Path(td) / f"bad-{name}"
            f.write_text(text, encoding="utf-8")
            try:
                read_schema(f) if name == "schema.json" else load_index_file(f)
                problems.append(f"повтор ключа в {name} прошёл")
            except (UsageError, MergeError) as e:
                if f"{words} повторяется" not in str(e) or isinstance(e, MergeError) is (name == "schema.json"):
                    problems.append(f"повтор ключа в {name}: не та ошибка — {type(e).__name__}: {e}")
        shared_yaml = Path(td) / "index-merge.yaml"       # << в YAML-индексе разбирается
        shared_yaml.write_text("docs/fx/merge:\n  map.yaml:\n    map: fx:map:demo\n    elements:\n"
                               "      fx:item:demo/1: &x {fields: [name]}\n"
                               "      fx:item:demo/2: {<<: *x, status: draft}\n", encoding="utf-8")
        if load_index_file(shared_yaml)["docs/fx/merge"]["map.yaml"]["elements"] != {
                "fx:item:demo/1": {"fields": ["name"]}, "fx:item:demo/2": {"fields": ["name"], "status": "draft"}}:
            problems.append("YAML-индекс с << не разобрался")

        # запись файла находок: временный файл — со своим именем, права и ссылка остаются; на месте файла папка или
        # папка только для чтения — отказ, файл не тронут; два слияния в одной папке идут по очереди
        wd = Path(td) / "write"
        wd.mkdir()
        shutil.copyfile(mx / "map.yaml", wd / "map.yaml")
        wf, foreign = wd / "map.findings.yaml", wd / "map.findings.yaml.tmp"
        wf.write_text(dump(base), encoding="utf-8")
        foreign.write_text("чужой", encoding="utf-8")
        os.chmod(wf, 0o640)
        merge_file(wf, [again], edges, merge_index, write=True)
        if foreign.read_text(encoding="utf-8") != "чужой" or stat.S_IMODE(wf.stat().st_mode) != 0o640 or \
                list(wd.glob(".map.findings.yaml.*.tmp")) or read_doc(wf) == base:
            problems.append("запись: чужой .tmp, права, свой временный файл или сам файл не те")
        real = wd / "real.findings.yaml"
        real.write_text(dump(base), encoding="utf-8")
        wf.unlink()
        wf.symlink_to(real)
        merge_file(wf, [again], edges, merge_index, write=True)
        if not wf.is_symlink() or read_doc(real) == base:
            problems.append("запись: ссылка стала файлом или её цель не записана")
        wf.unlink()
        wf.mkdir()
        try:
            merge_file(wf, [again], edges, merge_index, write=True)
            problems.append("запись: папка на месте файла находок — слияние прошло")
        except MergeError as e:
            if "не файл" not in e.problems[0] or list(wd.glob(".map.findings.yaml.*.tmp")):
                problems.append(f"запись: папка на месте файла — не тот отказ — {e}")
        wf.rmdir()
        wf.write_text(dump(base), encoding="utf-8")
        if hasattr(os, "geteuid") and os.geteuid() != 0:   # у root права папки не держат
            os.chmod(wd, 0o555)
            try:
                merge_file(wf, [again], edges, merge_index, write=True)
                problems.append("запись: папка только для чтения — слияние прошло")
            except MergeError as e:
                if "не записался" not in e.problems[0]:
                    problems.append(f"запись: папка только для чтения — не тот отказ — {e}")
            finally:
                os.chmod(wd, 0o755)
            if read_doc(wf) != base:
                problems.append("запись: после отказа файл изменился")
        def no_space(*_):                                 # сбой после временного файла: отказ, временного файла нет
            raise OSError(28, "No space left on device")

        was, real_replace = wf.read_bytes(), os.replace
        os.replace = no_space
        try:
            merge_file(wf, [again], edges, merge_index, write=True)
            problems.append("запись: сбой замены файла — слияние прошло")
        except MergeError as e:
            if "не записался" not in e.problems[0]:
                problems.append(f"запись: сбой замены файла — не тот отказ — {e}")
        finally:
            os.replace = real_replace
        if wf.read_bytes() != was or list(wd.glob(".map.findings.yaml.*.tmp")):
            problems.append("запись: после сбоя замены файл изменился или остался временный файл")
        done_merge = []
        with folder_lock(wd):                             # папка занята — второе слияние ждёт
            worker = threading.Thread(target=lambda: done_merge.append(
                merge_file(wf, [again], edges, merge_index, write=True)))
            worker.start()
            worker.join(0.3)
            waited = worker.is_alive()
        worker.join(10)
        if not waited or worker.is_alive() or not done_merge:
            problems.append("запись: второе слияние в той же папке не ждало первого")
        if hasattr(os, "fork"):                           # и между процессами: папку держит другой процесс — ждёт
            ready, ready_w = os.pipe()
            pid = os.fork()
            if pid == 0:
                try:
                    os.close(ready)
                    with folder_lock(wd):
                        os.write(ready_w, b"1")
                        time.sleep(1.0)
                finally:
                    os._exit(0)
            os.close(ready_w)
            got = os.read(ready, 1)                       # пусто — процесс не взял папку и вышел
            t0 = time.monotonic()
            merge_file(wf, [again], edges, merge_index, write=True)
            held = time.monotonic() - t0
            os.waitpid(pid, 0)
            os.close(ready)
            if not got or held < 0.5:
                problems.append("запись: слияние не ждало другого процесса, который держал папку")

        # CLI: check — коды выхода и JSON
        rc, out, _ = quiet(cmd_check, [str(fx / "seeded")], None, True)
        want = sum(int(v) for v in as_dict(as_dict(expected.get("cli")).get("seeded")).values())
        try:
            got = len(json.loads(out))
        except ValueError:
            got = None
        if rc != EXIT_FINDINGS or got != want:
            problems.append(f"check --json: код {rc}, находок {got}, ждём код 1 и {want}")
        rc, out, _ = quiet(cmd_check, [str(fx / "clean")], None, False)
        if rc != EXIT_OK or "находок нет" not in out:
            problems.append(f"check clean: код {rc} — {out.strip()[:200]}")

    lost = sorted(set(RULES) - seen)
    if lost:
        problems.append(f"правила без посева в фикстурах: {', '.join(lost)}")
    rc, out, _ = quiet(cmd_rules, False)
    table = {row[1]: row[2] for row in ([cell.strip() for cell in line.split("|")] for line in out.splitlines())}
    problems += [f"rules: у {k} в колонке тяжести «{table.get(k)}»" for k, r in RULES.items()
                 if table.get(k) != f"{r.severity} · решением не закрывают"]
    rc, out, _ = quiet(cmd_rules, True)
    if [(r.get("code"), r.get("act")) for r in json.loads(out)] != [(k, True) for k in RULES]:
        problems.append("rules --json: не у каждого правила реестра act: true")
    if problems:
        print(f"расхождений: {len(problems)}")
        for line in problems:
            print(f"  {line}")
        return EXIT_FINDINGS
    print("ок")
    return EXIT_OK


# ------------------------------------------------------------------ CLI

REPO_HELP = ("корень репозитория, от которого индекс по папкам называет папку карты, — тот же, что --repo утилиты; по "
             "умолчанию — репозиторий, где лежит модуль (папка над .claude), как у утилит")
INDEX_HELP = "индекс по папкам от утилиты метода (<метод>.py index --json): JSON или YAML"


def parser() -> argparse.ArgumentParser:
    ap = argparse.ArgumentParser(prog="context.py", description=__doc__,
                                 formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--selftest", action="store_true", help="самопроверка на фикстурах (то же — selftest)")
    sub = ap.add_subparsers(dest="cmd", metavar="команда")
    p = sub.add_parser("check", help="схема и правила CTX-… файлов общего контекста")
    p.add_argument("paths", nargs="+", metavar="ПУТЬ")
    p.add_argument("--index", metavar="ФАЙЛ", help=INDEX_HELP)
    p.add_argument("--repo", metavar="ПАПКА", help=REPO_HELP)
    p.add_argument("--json", action="store_true", help="находки списком JSON: path, code, severity, file, message, "
                                                       "item")
    p = sub.add_parser("merge", help="слить находки прогона аудита с файлом находок")
    p.add_argument("path", metavar="ФАЙЛ", help="файл находок <файл слоя>.findings.yaml; его может ещё не быть, а "
                                                "испорченный слияние не трогает")
    p.add_argument("--run", required=True, metavar="RUN.json",
                   help="прогон: {audit, lenses, refs, findings} — границы и находки в форме записи §4")
    p.add_argument("--map", dest="map_address", metavar="АДРЕС",
                   help="адрес карты <код>:map:<карта>: его получает новый файл, а с map того, что уже есть, он "
                        "должен совпасть")
    p.add_argument("--index", metavar="ФАЙЛ", help=INDEX_HELP)
    p.add_argument("--repo", metavar="ПАПКА", help=REPO_HELP)
    p.add_argument("--write", action="store_true", help="записать результат; файл без записей — удалить")
    p = sub.add_parser("rules", help="реестр правил CTX-…: тяжесть, закрывают ли находку решением, что проверяет")
    p.add_argument("--json", action="store_true", help="реестр списком JSON: code, severity, act (true — находку "
                                                       "решением не закрывают), rule, canon")
    sub.add_parser("selftest", help="самопроверка на фикстурах")
    return ap


def main(argv=None) -> int:
    ap = parser()
    a = ap.parse_args(argv)
    if a.selftest or a.cmd == "selftest":
        return selftest()
    if not a.cmd:
        ap.print_help()
        return EXIT_USAGE
    try:
        if getattr(a, "repo", None) and not Path(a.repo).is_dir():
            raise UsageError(f"--repo {a.repo}: папки нет")
        if a.cmd == "check":
            return cmd_check(a.paths, a.index, a.json, a.repo)
        if a.cmd == "merge":
            return cmd_merge(a.path, a.run, a.map_address, a.index, a.write, a.repo)
        if a.cmd == "rules":
            return cmd_rules(a.json)
        if a.cmd == "selftest":
            return selftest()
    except UsageError as e:
        print(f"context.py: {e}", file=sys.stderr)
        return EXIT_USAGE
    return EXIT_USAGE


if __name__ == "__main__":
    sys.exit(main())
