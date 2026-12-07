#!/usr/bin/env python3
"""xpm.py — утилита скилла xpm-deep-dive: машинная проверка карты процесса-опыта (XPM) и файлов общего контекста рядом
с ней, сборка её читаемого вида map.md, заведение новой карты, PDF подготовки к сессии картирования, адреса элементов
карты, реестр правил и самопроверка.

Карта — docs/xpm/<map>/map.yaml по схеме schemas/map.schema.json скилла; рядом — map.md, его собирает build, вид
карты map.view.yaml — закрепления раскладки по схеме schemas/view.schema.json, необязательный, и файлы общего
контекста методов — map.comments.yaml, map.changes.yaml, map.marks.yaml, map.findings.yaml
(.claude/rules/method-layers.md §4): их проверяет общая проверка .claude/skills/method-context/ по индексу карты.
Подготовка к сессии — .claude/skills/entrypoint/state/xpm/<map>/prep.yaml по схеме schemas/prep.schema.json.

Запуск — Python окружения скилла (ставит scripts/install.sh) и всегда с -I: файлы карт — данные, а не код.
  ~/.cache/xpm-deep-dive/venv/bin/python -I .claude/skills/xpm-deep-dive/scripts/xpm.py <команда> …

  check [MAP…] [--json] [--repo PATH]     схема, машинные правила, подготовка к сессии (PREP-SCHEMA), вид карты
                                          (VIEW-SCHEMA, XPM-V01) и файлы общего контекста рядом с картой (CTX-…); без
                                          MAP — все docs/xpm/*/map.yaml
  build [MAP…] [--repo PATH]              собрать map.md рядом с map.yaml; без MAP — все карты
  new NAME [--modality "как есть"|"как будет"|гибрид] [--actor ИМЯ] [--repo PATH]
                                          добавить docs/xpm/<slug>/map.yaml: паспорт и дорожка-актор
  prep-pdf MAP [--for facilitator|participants] [--out PATH] [--html] [--repo PATH]
                                          PDF из prep.yaml (headless Chromium): ведущему — всё и заготовка карты;
                                          участникам — рассылка заранее: когда, зачем, кто, план, что принести;
                                          без участников или вопросов PDF не собирается
  index [MAP…] [--json] [--repo PATH]     адреса элементов карты для общего контекста: карта, её части, подготовка;
                                          ключ --json — путь папки карты от корня репозитория; карта не читается или
                                          не проходит схему — индекс пуст, причина в stderr, код 1
  rules [--json]                          реестр машинных правил вместе с правилами CTX-… общей проверки: тяжесть и
                                          какие находки решением не закрывают
  selftest, --selftest                    check, build и index на фикстурах scripts/fixtures/, файлах общего контекста
                                          и картах набора примеров examples/clinic/

MAP — slug папки docs/xpm/<slug>/, путь к папке карты или к map.yaml; у prep-pdf — slug папки
state/xpm/<slug>/ оркестратора, путь к prep.yaml или к его папке. Корень репозитория — --repo, иначе репозиторий,
в котором лежит скилл. Соседние карты (pair, map узла) — папки рядом с папкой карты: у карт проекта это
docs/xpm/<slug>/.

Карту и подготовку любая команда читает строго (README method-context, «Строгое чтение своих файлов»): с повтором
ключа, циклом или бомбой псевдонимов файл не прочитан. У карты check даёт одну XPM-SCHEMA, остальные правила по ней
молчат, index пуст, build отказывает; у подготовки — одну PREP-SCHEMA, а prep-pdf отказывает; у вида — одну
VIEW-SCHEMA, а закрепления не сверяются.

Предупреждения и подсказки, которые человек решил «принята» или «ложная» в файле находок карты (audit: xpm.py,
lens: check), check не показывает и не считает; на ошибке и на правиле, которое решением не закрывают (rules), решение
не действует — рядом с находкой CTX-A02.

Коды выхода: 0 — без ошибок (предупреждения и подсказки не мешают); 1 — есть находки error, map.yaml или prep.yaml не
читается или не проходит схему, самопроверка нашла расхождения; 2 — ошибка вызова или окружения (нет карты, нет
PyYAML и jsonschema, нет Chromium).
"""
from __future__ import annotations

import argparse
import copy
import datetime
import hashlib
import html
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from collections import Counter
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import NamedTuple

HERE = Path(__file__).resolve().parent
SKILL = HERE.parent
SKILLS = SKILL.parent
REPO = SKILL.parents[2]
SCHEMAS = SKILL / "schemas"
PREP_ASSETS = HERE / "prep"
FIXTURES = HERE / "fixtures"
EXAMPLES = SKILL / "examples"                       # набор примеров — папка, в ней папка на карту: <набор>/<карта>/
PREP_EXAMPLE = EXAMPLES / "clinic" / "zapis-k-vrachu"   # пример с подготовкой: её prep.yaml — образец самопроверки
DOCS_XPM = Path("docs") / "xpm"
MATERIALS = Path("docs") / "business" / "material.md"
STATE_XPM = Path(".claude") / "skills" / "entrypoint" / "state" / "xpm"
SKILL_OUT = Path(".claude") / "skills" / "xpm-deep-dive" / "out"
XPM_HOME = Path(os.environ.get("XPM_HOME") or (Path.home() / ".cache" / "xpm-deep-dive"))
VENV_PY = XPM_HOME / "venv" / "bin" / "python"
VENVS = (
    VENV_PY,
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
    if os.environ.get("XPM_NOVENV") != "1":
        seen = set()
        for py in VENVS:
            key = str(py)
            if key in seen:
                continue
            seen.add(key)
            if _venv_ready(py):
                os.environ["XPM_NOVENV"] = "1"
                os.execv(str(py), [str(py), "-I", str(Path(__file__).resolve()), *sys.argv[1:]])
    sys.stderr.write("xpm.py: нет PyYAML и jsonschema — поставьте окружение: "
                     ".claude/skills/xpm-deep-dive/scripts/install.sh\n")
    sys.exit(EXIT_USAGE)


_reexec()
import yaml  # noqa: E402
from jsonschema import Draft202012Validator  # noqa: E402

sys.path.insert(0, str(SKILLS / "method-context" / "scripts"))
import context as ctx  # noqa: E402 — файлы общего контекста: одна проверка на четыре утилиты методов


class UsageError(Exception):
    """Ошибка вызова или окружения — код выхода 2."""


# ------------------------------------------------------------------ правила и слова

class Rule(NamedTuple):
    severity: str          # тяжесть
    checks: str            # что проверяет
    act: bool = False      # решением не закрывают: находку закрывает действие или отметка в самой записи (канон
    #                        слоёв методов §4); суждение — эвристика или то, что метод разрешает оставить


ACT = True
RULES = {code: Rule(*row) for code, row in {   # код: (тяжесть, что проверяет, ACT)
    "XPM-SCHEMA": ("error", "файл читается строго (YAML без повторов ключей) и проходит схему"),
    "PREP-SCHEMA": ("error", "подготовка к сессии (prep.yaml) читается строго и проходит схему; map — эта карта"),
    "VIEW-SCHEMA": ("error", "вид карты (map.view.yaml), если он есть, читается строго и проходит схему; map — эта "
                             "карта"),
    "XPM-S01": ("warning", "паспорт: name, system, purpose, position, modality, boundary.start и end, authors", ACT),
    "XPM-S02": ("warning", "есть актор; дорожка-агент не стоит выше актора", ACT),
    "XPM-S03": ("error", "ссылки на дорожки, ряды, каналы, узлы и вложенные карты целы; id и линии не повторяются"),
    "XPM-S04": ("warning", "дорожка-машина помечена внешней", ACT),
    "XPM-S06": ("error", "взаимодействие связывает ключевые точки разных дорожек"),
    "XPM-S07": ("warning", "у точки есть вход: входящая линия, связь от старт-события или edge: начало; висячая точка",
                ACT),
    "XPM-S08": ("warning", "у точки есть линии тока, а не только взаимодействия", ACT),
    "XPM-S09": ("warning", "парная карта есть и она другой модальности", ACT),
    "XPM-S13": ("warning", "у точки с основанием «контакт» есть вторая сторона встречи: взаимодействие или отметка "
                           "совместной точки"),
    "XPM-S14": ("info", "у каждой точки есть основание (basis); одна находка на карту", ACT),
    "XPM-S15": ("info", "у дорожки агента больше двух точек или барьеры в них; иначе — кандидат в отметку совместной "
                        "точки"),
    "XPM-C01": ("warning", "имя точки не начинается с глагола; мысль потребителя — не находка"),
    "XPM-C02": ("warning", "в имени точки нет канала карты"),
    "XPM-C05": ("warning", "у точки есть вход и выход: in или выход точки своей дорожки по линии тока; out или "
                           "вердикты таблицы решений", ACT),
    "XPM-C06": ("warning", "у барьера есть средства", ACT),
    "XPM-C07": ("info", "у точки вне контроля есть причина", ACT),
    "XPM-C08": ("warning", "мыслительная позиция не совпадает с актором"),
    "XPM-C21": ("warning", "у каждого узла — точки, триггера, события — есть канал (channels); одна находка на карту", ACT),
    "XPM-F01": ("warning", "триггер: вопрос в имени, от двух веток, ветки подписаны или есть таблица решений; строка "
                           "таблицы триггера ведёт в узел (to), строка таблицы точки даёт вердикт (verdict)", ACT),
    "XPM-F02": ("warning", "событие без вопроса; у старта есть исходящая линия, у вехи — attach", ACT),
    "XPM-F03": ("info", "развилка у точки без триггера"),
    "XPM-F04": ("warning", "у задержки есть время и причина", ACT),
    "XPM-F05": ("info", "штриховая линия подписана тем, что держит переход: есть подпись, она не ответ на условие и "
                        "говорит об ожидании, уходе или остановке"),
    "XPM-F06": ("info", "открытые серые зоны и белые пятна; у карты stable — warning", ACT),
    "XPM-F08": ("info", "на карте отмечено начало: edge: начало или старт-событие", ACT),
    "XPM-F09": ("warning", "map.md собран из текущего map.yaml", ACT),
    "XPM-F10": ("info", "барьер со словами остановки или ожидания, а исходящие линии тока точки сплошные"),
    "XPM-F11": ("warning", "у опциональной точки есть условие (condition)", ACT),
    "XPM-F12": ("warning", "нет лишнего узла завершения: «Конец», «Процесс завершён» без исходящих линий"),
    "XPM-F13": ("info", "у возврата есть условие: ветка триггера или подпись", ACT),
    "XPM-F14": ("info", "у передачи на стыке с актором есть канал: у линии, у пункта выхода или пункта входа"),
    "XPM-L01": ("error", "связь по форме канона: адрес вида, на который карта ссылается, без ссылок вниз и между картами; "
                         "связь с адресом и родом у сущности одна"),
    "XPM-L02": ("warning", "связь на своём месте и своего рода: вид адреса держит та сущность и тем родом, что в таблице "
                           "связей слоя", ACT),
    "XPM-L03": ("info", "пояснение связи — допущение: владелец его не подтвердил; у карты stable — warning", ACT),
    "XPM-L05": ("warning", "у связи есть пояснение (why): на сессии его дописывают после; у карты stable — error", ACT),
    "XPM-V01": ("warning", "закрепление вида ведёт на узел или линию карты и не спорит с ней: ряд — из рядов дорожки "
                           "узла, у узла без своего ряда; точки излома — на дорожках и рядах карты; стороны — по виду "
                           "линии; подпись — у линии с подписью или каналом; на элемент одно закрепление", ACT),
}.items()}
ACTS = frozenset(code for code, r in RULES.items() if r.act)   # решением не закрывают — для общей проверки
STABLE_SEVERITY = {"XPM-F06": "warning", "XPM-L03": "warning", "XPM-L05": "error"}   # тяжесть у карты stable
CTX_RULES = {k: Rule(r.severity, r.checks, r.act) for k, r in ctx.RULES.items()}   # CTX-… — у общей проверки
ALL_RULES = {**RULES, **CTX_RULES}
TOOL = "xpm.py"            # audit записи решения человека по машинной находке утилиты (канон слоёв методов §4)
SEV_ORDER = {"error": 0, "warning": 1, "info": 2}
SEV_WORD = {"error": "ошибка", "warning": "предупреждение", "info": "к сведению"}

# Значения закрытых списков — слова автора метода (.claude/rules/method-layers.md §1): map.md и PDF подготовки пишут
# их без пересказа. Порядок — как в схемах, сверку держит selftest (ENUMS). Латиницей — статус записи и вид узла (он
# же вид адреса xpm:point · trigger · event): для человека у них — слова STATUS и TYPE_WORD.
MODALITY = ("как есть", "как будет", "гибрид")
PERSPECTIVE = ("путь героя", "конвейер ценности", "временной цикл")
LANE_KIND = ("актор", "агент")
FORM = ("человек", "машина")
EDGE = ("начало", "продолжение")
CONTROL = ("под контролем", "вне контроля")
NODE_BASIS = ("решение", "изменение", "контакт")
ROLE = ("старт", "веха", "управляющее", "зарубка", "внешний сигнал")
NATURE = ("данные", "вещь")
MEANS_STATUS = ("есть", "строим", "кандидат")
BARRIER_BASIS = ("исследование", "гипотеза", "допущение")
LINK_TYPE = ("ток", "взаимодействие")
LINK_STYLE = ("сплошная", "штриховая")
DIRECTION = ("направленное", "синхронное")
ZONE_KIND = ("серая зона", "белое пятно")
FORMAT = ("очно", "удалённо")
DEPTH = ("обзор", "детальная проработка")
SESSION_ROLE = ("выгодополучатель", "эксперт", "решающий", "проектировщик")
PREP_STATE = ("собирается", "готова", "проведена")
# Условие в корне prep.schema.json (then): у «готова» и «проведена» есть участники и вопросы. Без них не собрать и PDF —
# при любом статусе. Ключи — из then, слова — здесь: чего нет, как исправить, что без этого не видно.
READY_PART = {"participants": ("участников", "добавьте участников", {"готова": "кого звать", "проведена": "кто был"}),
              "blocks": ("вопросов", "добавьте блок вопросов",
                         {"готова": "о чём спрашивать", "проведена": "о чём спрашивали"})}
READY_WHY = {"готова": "с подготовкой идут на встречу", "проведена": "встреча прошла"}
AT_HINT = "дата и время по RFC 3339 в кавычках: \"2026-11-29T14:05:00+03:00\""
ENUMS = (   # (схема, путь к списку в ней, список утилиты) — selftest сверяет их
    ("map", "#/$defs/passport/properties/modality", MODALITY),
    ("map", "#/$defs/passport/properties/perspective", PERSPECTIVE),
    ("map", "#/$defs/lane/properties/kind", LANE_KIND),
    ("map", "#/$defs/lane/properties/form", FORM),
    ("map", "#/$defs/participant/oneOf/1/properties/form", FORM),
    ("map", "#/$defs/node/properties/edge", EDGE),
    ("map", "#/$defs/node/properties/control", CONTROL),
    ("map", "#/$defs/node/properties/basis", NODE_BASIS),
    ("map", "#/$defs/node/properties/role", ROLE),
    ("map", "#/$defs/item/oneOf/1/properties/nature", NATURE),
    ("map", "#/$defs/meansStatus", MEANS_STATUS),
    ("map", "#/$defs/barrier/properties/basis", BARRIER_BASIS),
    ("map", "#/$defs/link/properties/type", LINK_TYPE),
    ("map", "#/$defs/link/properties/style", LINK_STYLE),
    ("map", "#/$defs/link/properties/direction", DIRECTION),
    ("map", "#/$defs/zone/properties/kind", ZONE_KIND),
    ("prep", "#/properties/session/properties/format", FORMAT),
    ("prep", "#/properties/frame/properties/depth", DEPTH),
    ("prep", "#/properties/frame/properties/modality", MODALITY),
    ("prep", "#/properties/frame/properties/perspective", PERSPECTIVE),
    ("prep", "#/properties/participants/items/properties/session_role", SESSION_ROLE),
    ("prep", "#/$defs/status/properties/state", PREP_STATE),
)
STATUS = {"draft": "в работе", "stable": "закрыта"}
TYPE_WORD = {"point": "точка", "trigger": "триггер", "event": "событие"}
# Адреса элементов карты для общего контекста (.claude/rules/method-layers.md §1, §4): xpm:<вид>:<карта>/<id>, карта
# целиком — xpm:map:<карта>, подготовка к сессии — xpm:prep:<карта>. Вид — ключ части в единственном числе, у узла — его
# type. Поля элемента — ключи его определения в схеме; у карты целиком — поля паспорта и части карты без своего id.
ENTITY_KIND = {"lanes": "lane", "stages": "stage", "channels": "channel", "zones": "zone", "corridors": "corridor"}
SCHEMA_DEF = {"map": "passport", "lane": "lane", "stage": "stage", "channel": "channel", "point": "node",
              "trigger": "node", "event": "node", "zone": "zone", "corridor": "corridor"}
MAP_PARTS = ("links", "legend")       # линии и легенда — без своего id: поля карты целиком
ELEMENT_WORD = {"map": "карта", "lane": "дорожка", "stage": "этап", "channel": "канал", "point": "ключевая точка",
                "trigger": "триггер", "event": "событие", "zone": "зона", "corridor": "коридор",
                "prep": "подготовка к сессии"}
TYPE_CASES = {"point": ("точка", "точки", "точке"), "trigger": ("триггер", "триггера", "триггеру"),
              "event": ("событие", "события", "событию"), None: ("узел", "узла", "узлу")}
EMPTY_CELLS = {"—", "–", "-"}
# связи — по .claude/rules/method-layers.md §1–3, таблица связей слоя — docs/xpm/README.md § Связи
ADDRESS = re.compile(r"^([a-z]+):([a-z][a-z0-9-]*)(?::(\S+))?$")     # та же форма, что address в схеме
HM_ID = re.compile(r"^([a-z0-9]+(?:-[a-z0-9]+)*)/([А-ЯЁ]+)-([1-9][0-9]*)$")
REL = ("источник", "раскрывает", "соответствует", "служит", "проверяет", "воплощает", "возвращает")
LINKS = {   # вид адреса: (с чем связь, кто её держит, роды)
    "business:business-problem": ("с проблемой бизнеса", ("map",), ("служит",)),
    "business:offering": ("с продуктом или услугой бизнеса", ("map",), ("раскрывает",)),
    "hm:goal": ("с целью Карты гипотез", ("map",), ("служит",)),
    "hm:hypothesis": ("с гипотезой Карты гипотез", ("map", "node"), ("источник", "возвращает")),
    "ajtbd:segment": ("с сегментом", ("actor",), ("соответствует",)),
    "business:stakeholder": ("со стейкхолдером", ("lane", "participant"), ("соответствует",)),
    "business:channel": ("с каналом бизнеса", ("channel",), ("соответствует",)),
    "business:material": ("с материалом", ("node",), ("источник",)),
    "ajtbd:job": ("с работой сегмента", ("actor-point",), ("раскрывает",)),
    "ajtbd:segment-problem": ("с трением сегмента", ("actor-point",), ("раскрывает",)),
}
HM_PREFIX = {"goal": "Ц", "hypothesis": "Г"}
PLACE = {"map": "паспорт карты", "lane": "дорожка", "actor": "дорожка актора", "channel": "канал карты",
         "node": "узел", "actor-point": "ключевая точка актора", "participant": "участник совместной точки"}
PLACE_OF = {"actor": "lane", "actor-point": "node"}   # место внутри своего вида сущности
PLACE_FIX = {"actor": "у агента: сегмент держит дорожка актора, агент служит процессу и сегмента не несёт — перенесите "
                      "связь на дорожку актора или уберите её",
             "actor-point": "не у ключевой точки актора: работу и трение сегмента держат точки актора, у точек агентов, "
                            "триггеров и событий их нет — перенесите связь на точку актора или уберите её"}
CLAIM_ORIGIN = {"слова": "слова участника", "материал": "материалы заказчика", "эксперт": "суждение эксперта",
                "агент": "предложение агента"}
FILLS = {"lanes": "дорожки", "points": "точки", "links": "линии", "in": "входы", "out": "выходы",
         "channels": "каналы", "actions": "действия", "barriers": "барьеры", "means": "средства",
         "events": "события", "triggers": "триггеры", "stages": "этапы", "zones": "зоны"}
HYP_KIND = {"point": "точка", "barrier": "барьер", "lane": "дорожка", "channel": "канал", "link": "линия",
            "event": "событие"}
FORBIDDEN = {"point": ("role", "source", "code", "attach"),
             "trigger": ("role", "attach", "optional", "condition", "control", "joint"),
             "event": ("table", "optional", "condition", "control", "joint")}
# F05: подпись штриховой — ответ на условие, а не ожидание; короткие списки — лучше пропустить, чем шуметь
ANSWER_WORDS = {"да", "нет", "иначе", "отказ", "отказано", "одобрено", "подходит", "не подходит", "верно", "неверно",
                "есть", "нет данных"}
ANSWER_START = ("если ", "если,", "при условии", "иначе ", "в случае ")
WAIT_STEMS = ("ожида", "жд", "задерж", "пока", "долг", "минут", "час", "сут", "дн", "недел", "месяц", "не всегда",
              "может", "броса", "уход", "теря", "через")
# F05: подпись штриховой говорит, что держит переход, — ожидание, уход, остановка или период; слова — целиком
# (HOLD_WORDS) и началом слова (HOLD_STARTS). Нет ни одного — подсказка: подпись, скорее всего, итог прошлого шага
HOLD_WORDS = {"до", "пока", "не", "нет", "без", "ни", "раз", "когда", "через", "накануне", "после"}
HOLD_STARTS = ("ожида", "жд", "задерж", "долг", "минут", "час", "сут", "дн", "день", "недел", "месяц", "кажд", "ежедн",
               "утр", "вечер", "мож", "броса", "уход", "уйд", "теря", "застрева", "очеред", "срыва", "сорва", "отклад",
               "перенос", "опазд", "забыв", "медлен", "поздн")
# F10: барьер держит переход — в нём слова остановки или ожидания; началом слова и после «не»; короткий список — лучше
# пропустить, чем шуметь: барьер потерь без остановки («неудобно», «путают») остаётся только в блоке
STOP_STARTS = ("застрева", "очеред", "ожида", "жд", "уход", "уйд", "броса", "срыва", "сорва", "отклад")
STOP_AFTER_NOT = ("запуска", "пуска", "уш", "отправ", "доход", "дозвон")
# F12: лишний узел завершения — имя только из этих слов (ё → е); короткий список, лучше пропустить, чем шуметь
END_WORDS = {"конец", "завершен", "завершена", "завершено", "завершение", "завершился", "завершилась",
             "завершилось", "закончен", "закончена", "закончено", "окончен", "окончена", "окончено", "окончание",
             "готово", "финиш", "end", "finish", "done"}
END_FILLERS = {"процесс", "процесса", "работа", "работы", "все", "карта", "карты"}

# C01: осторожная эвристика глагола в имени точки — лучше пропустить, чем шуметь
VERB_TAIL = re.compile(r"(?:[аяеиуы]ть|ться|тись|чь|чься)$")
NOT_VERB = {"мать", "печать", "кровать", "благодать", "знать", "стать", "рать", "гать", "тать", "зять", "память",
            "нить", "сеть", "плеть", "треть", "клеть", "прыть", "путь", "суть", "ртуть", "жуть", "муть", "чуть",
            "опять", "вспять", "пять", "девять", "десять", "ночь", "полночь", "дочь", "речь", "печь", "течь",
            "мелочь", "сволочь", "желчь", "горечь"}
FINITE_VERBS = {
    "звонит", "звонят", "перезванивает", "перезванивают", "записывает", "записывают", "записывается",
    "записываются", "приходит", "приходят", "оплачивает", "оплачивают", "получает", "получают", "проверяет",
    "проверяют", "отправляет", "отправляют", "заполняет", "заполняют", "выбирает", "выбирают", "ждет", "ждут",
    "подтверждает", "подтверждают", "оформляет", "оформляют", "принимает", "принимают", "сдает", "сдают",
    "создает", "создают", "передает", "передают", "выдает", "выдают", "согласует", "согласуют", "вносит", "вносят",
    "пишет", "пишут", "отвечает", "отвечают", "уточняет", "уточняют", "назначает", "назначают", "отменяет",
    "отменяют", "переносит", "переносят", "ищет", "ищут", "сообщает", "сообщают", "уведомляет", "уведомляют",
    "смотрит", "смотрят", "открывает", "открывают", "нажимает", "нажимают", "загружает", "загружают", "готовит",
    "готовят"}
THOUGHT_START = {"хочу", "я", "мне", "где", "когда"}
# C02: окончания слова после основы имени канала — имя канала в падежах и прилагательных
CASE_ENDINGS = ("", "а", "я", "ы", "и", "е", "у", "ю", "ь", "ой", "ою", "ей", "ею", "ам", "ям", "ами", "ями", "ах",
                "ях", "ом", "ем", "ов", "ев", "ия", "ии", "ию", "ией", "ий", "ью", "ого", "его", "ому", "ему", "ым",
                "им", "ых", "их", "ая", "яя", "ую", "юю", "ое", "ее", "ые", "ие", "ный", "ная", "ное", "ные", "ного",
                "ному", "ным", "ных", "ной")
LETTER = "0-9a-zа-я"

TRANSLIT = {"а": "a", "б": "b", "в": "v", "г": "g", "д": "d", "е": "e", "ё": "e", "ж": "zh", "з": "z", "и": "i",
            "й": "y", "к": "k", "л": "l", "м": "m", "н": "n", "о": "o", "п": "p", "р": "r", "с": "s", "т": "t",
            "у": "u", "ф": "f", "х": "kh", "ц": "ts", "ч": "ch", "ш": "sh", "щ": "shch", "ъ": "", "ы": "y", "ь": "",
            "э": "e", "ю": "yu", "я": "ya"}
SLUG = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")
MD_HASH = re.compile(r"sha256:([0-9a-f]{64})")


# ------------------------------------------------------------------ данные

def as_list(x):
    return x if isinstance(x, list) else []


def as_dict(x):
    return x if isinstance(x, dict) else {}


def txt(x) -> str:
    return " ".join(x.split()) if isinstance(x, str) else ""


def known(x, allowed, default: str = "") -> str:
    """Значение закрытого списка, если оно из списка, иначе default: битый файл не роняет ни сборку, ни проверки."""
    return x if isinstance(x, str) and x in allowed else default


def sid(x):
    """id как строка: число из YAML без кавычек приводится к строке (схема его всё равно отметит)."""
    if x is None or isinstance(x, bool):
        return None
    if isinstance(x, (str, int, float)):
        return str(x)
    return None


def texts(x) -> list[str]:
    return [txt(t) for t in as_list(x) if txt(t)]


def item_text(x, key: str = "text") -> str:
    """Текст пункта: строка или словарь с полем key — вход, выход, средство (text), участник совместной точки
    (name)."""
    if isinstance(x, dict):
        return txt(x.get(key))
    return txt(x)


def item_texts(x, key: str = "text") -> list[str]:
    return [t for t in (item_text(v, key) for v in as_list(x)) if t]


def remedy_status(r) -> str:
    """Пометка средства барьера: строка — кандидат."""
    st = r.get("status") if isinstance(r, dict) else None
    return st if st in MEANS_STATUS else "кандидат"


def empty(x) -> bool:
    if isinstance(x, list):
        return not texts(x)
    return not txt(x)


def plural(n, one, few, many):
    k = abs(n) % 100
    if 10 < k < 20:
        return many
    k %= 10
    return one if k == 1 else few if 2 <= k <= 4 else many


def short(s, n=70):
    s = txt(s).strip("«»\"' ")
    return s if len(s) <= n else s[: n - 1].rstrip() + "…"


def norm(s) -> str:
    return re.sub(r"\s+", " ", txt(s).lower().replace("ё", "е")).strip(" .,;:!?«»\"'")


def load_yaml(path: Path):
    """→ (данные, None) или (None, что не так словами и как исправить). Читает строго, как общий модуль (README
    method-context, «Строгое чтение своих файлов»): повтор ключа, цикл и бомба псевдонимов — файл не прочитан, иначе
    последний ключ молча затёр бы остальные."""
    try:
        text = path.read_text(encoding="utf-8")
    except UnicodeDecodeError:
        return None, "не в UTF-8 — пересохраните файл в UTF-8"
    except OSError as e:
        return None, f"не читается: {e.strerror or e}"
    try:
        data, errors = ctx.parse_yaml(text, merge=True)
    except yaml.YAMLError as e:
        mark, cause = getattr(e, "problem_mark", None), e.__cause__   # причина есть, когда не строится значение
        where = f" (строка {mark.line + 1}, столбец {mark.column + 1})" if mark is not None else ""
        problem = getattr(e, "problem", None) or str(e).splitlines()[0]
        fix = 'возьмите значение в кавычки: "2026-11-30"' if isinstance(cause, ValueError) else \
            "исправьте значение" if cause is not None else "исправьте синтаксис"
        return None, f"не читается как YAML{where}: {problem} — {fix}"
    if errors:
        more = f"; и ещё таких мест: {len(errors) - 5}" if len(errors) > 5 else ""
        return None, f"не читается строго — {'; '.join(errors[:5])}{more}"
    return data, None


def _canon(x):
    if isinstance(x, dict):
        return {str(k): _canon(v) for k, v in x.items()}
    if isinstance(x, list):
        return [_canon(v) for v in x]
    return x


def source_hash(data) -> str:
    """Хэш содержимого map.yaml: разобранный YAML без комментариев и форматирования."""
    blob = json.dumps(_canon(data), ensure_ascii=False, sort_keys=True, separators=(",", ":"), default=str)
    return hashlib.sha256(blob.encode("utf-8")).hexdigest()


def show(p: Path, repo: Path | None = None) -> str:
    """Путь для сообщений: от корня репозитория, иначе от текущей папки, иначе как есть."""
    p = Path(p).resolve()
    for base in ([repo] if repo else []) + [Path.cwd()]:
        try:
            return str(p.relative_to(Path(base).resolve()))
        except ValueError:
            continue
    return str(p)


# ------------------------------------------------------------------ схемы

_VALIDATORS = {}


def validator(kind: str):
    if kind not in _VALIDATORS:
        path = SCHEMAS / f"{kind}.schema.json"
        try:
            schema = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError) as e:
            raise UsageError(f"схема {show(path)} не читается: {e}") from e
        Draft202012Validator.check_schema(schema)
        _VALIDATORS[kind] = Draft202012Validator(schema)
    return _VALIDATORS[kind]


def fmt_path(path) -> str:
    out = ""
    for p in path:
        out += f"[{p}]" if isinstance(p, int) else (f".{p}" if out else str(p))
    return out or "(корень)"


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


TYPE_WANT = {"string": "строка", "integer": "целое число", "number": "число", "boolean": "да/нет (true/false)",
             "array": "список", "object": "словарь"}


def required_name(e) -> str:
    m = re.search(r"'(.+?)' is a required property", e.message)
    return m.group(1) if m else "?"


def ready_message(key: str, state: str) -> str:
    """Нарушено условие в корне prep.schema.json: статус «готова» или «проведена», а участников или вопросов нет."""
    none, add, unseen = READY_PART[key]
    return (f"статус «{state}» значит, что {READY_WHY[state]}, а {none} в подготовке нет: {unseen[state]}, не видно — "
            f"{add} или верните статус «собирается» без at")


def schema_message(e) -> str:
    v, inst = e.validator, e.instance
    if list(e.absolute_path) == ["status"] and isinstance(inst, dict):
        if v == "required" and required_name(e) == "at":
            return f"у статуса «{inst.get('state')}» нет времени (at) — добавьте at, когда статус поставили: {AT_HINT}"
        if v == "not":
            return "у статуса «собирается» времени (at) не бывает — уберите at или поставьте «готова» или «проведена»"
    if v == "required":
        return f"нет обязательного поля «{required_name(e)}» — допишите его"
    if v == "additionalProperties":
        tail = e.message.split("(", 1)[1] if "(" in e.message else ""
        extra = ", ".join(f"«{x}»" for x in re.findall(r"'([^']+)'", tail))
        if list(e.absolute_path)[-1:] == ["set"] and isinstance(e.schema, dict):     # закрепление вида: узел или линия
            whom = ("узлу задают col, row и gap, а out, in, via, over и label — линии"
                    if "узлу" in str(e.schema.get("description")) else
                    "линии задают out, in, via, over и label, а col, row и gap — узлу")
            return f"лишнее поле {extra} — {whom}: уберите его или поправьте ref"
        return f"лишнее поле {extra} — в схеме такого нет: уберите его или назовите по схеме"
    if v == "enum":
        allowed = ", ".join(f"«{x}»" for x in e.validator_value)
        return f"значение {json.dumps(inst, ensure_ascii=False)} не из списка — возьмите одно из: {allowed}"
    if v == "const" and list(e.absolute_path) in (["xpm"], ["xpm-prep"], ["xpm-view"]) and isinstance(inst, int) \
            and not isinstance(inst, bool):
        want = e.validator_value
        if inst < want:
            return (f"формат {inst}, нужен {want} — утилиты перевода нет: приведите файл к схеме формата {want}, а что "
                    "не сходится, называют остальные находки схемы")
        return f"формат {inst}, а скилл знает формат {want} — обновите скилл из шаблона"
    if v == "const":
        return f"здесь должно быть {json.dumps(e.validator_value, ensure_ascii=False)}, а стоит " \
               f"{json.dumps(inst, ensure_ascii=False, default=str)}"
    if v == "type":
        want = e.validator_value
        if want == "string" and isinstance(inst, (int, float)) and not isinstance(inst, bool):
            return f"значение {inst} — число, а нужна строка: возьмите в кавычки — \"{inst}\""
        if want == "string" and isinstance(inst, datetime.date):
            return f"дата {inst.isoformat()} без кавычек читается датой, а нужна строка: возьмите в кавычки — " \
                   f"\"{inst.isoformat()}\""
        return f"здесь нужен тип «{TYPE_WANT.get(want, want)}», а стоит «{_type_word(inst)}»"
    if v == "minLength":
        return "пустая строка — напишите текст или уберите поле"
    if v == "minItems":
        return f"список пуст — нужен хотя бы {e.validator_value} элемент"
    if v == "minProperties":
        return "пусто — задайте хотя бы одно поле или уберите его"
    if v == "pattern":
        if str(e.validator_value).startswith("^business:material:"):
            return (f"«{inst}» — не адрес материала: business:material:<slug>, где slug — строка "
                    "docs/business/material.md")
        if str(e.validator_value).startswith("^business:stakeholder:"):
            return (f"«{inst}» — не адрес стейкхолдера: business:stakeholder:<slug>, где slug — строка "
                    "docs/business/stakeholder.md")
        if str(e.validator_value).startswith("^xpm:map:"):
            return f"«{inst}» — не адрес карты: xpm:map:<map>, где map — папка docs/xpm/<map>/"
        if str(e.validator_value).startswith("^xpm:(?:"):
            return (f"«{inst}» — не адрес узла или линии: узел — xpm:<вид>:<map>/<id>, вид — point, trigger или "
                    "event по type узла; линия — xpm:link:<map>/<from>><to>")
        if e.validator_value == r"\S":
            return "пояснение пустое — напишите, что было плохо: что на что легло или куда ушла линия"
        if str(e.validator_value).startswith("^[a-z]+:"):
            return (f"«{inst}» — не адрес связи: запись слоя — <слой>:<вид>:<slug>, элемент метода — "
                    "<код>:<вид>:<карта>/<id>, например business:business-problem:<slug> или hm:goal:<карта>/Ц-1")
        if "T([01][0-9]" in str(e.validator_value):
            return f"«{inst}» — не дата и время с часовым поясом: нужны {AT_HINT}"
        if "[0-9]{4}" in str(e.validator_value):
            return f"«{inst}» — не дата: дата — строка ГГГГ-ММ-ДД в кавычках"
        if "a-z0-9" in str(e.validator_value) and "А-Я" not in str(e.validator_value):
            return f"«{inst}» — не slug: латиница, цифры и дефисы (kebab-case)"
        return f"«{inst}» — не id: буквы, цифры, точка, дефис и подчёркивание, начало — буква или цифра"
    if v == "uniqueItems":
        return "в списке повторы — оставьте по одному"
    if v == "oneOf":                                 # строка или словарь: у словаря назвать лишнее и недостающее
        what = (e.schema.get("description") or "").rstrip(".") if isinstance(e.schema, dict) else ""
        obj = next((s for s in e.validator_value if isinstance(s, dict) and s.get("type") == "object"), None)
        if isinstance(inst, dict) and obj:
            props, need = set(obj.get("properties", {})), set(obj.get("required", []))
            parts = [f"лишнее поле «{k}»" for k in inst if k not in props]
            parts += [f"нет поля «{k}»" for k in sorted(need - set(inst))]
            if parts:
                return f"{'; '.join(parts)} — {what[:1].lower() + what[1:] if what else 'см. схему'}"
            k = e.validator_value.index(obj)         # поля на месте — назвать ошибку внутри словаря
            inner = [c for c in (e.context or []) if list(c.schema_path)[:1] == [k]]
            if inner:
                c = max(inner, key=lambda c: len(c.relative_path))
                return f"{fmt_path(list(c.relative_path))}: {schema_message(c)}" if c.relative_path \
                    else schema_message(c)
        return f"не по форме — {what[:1].lower() + what[1:] if what else 'строка или словарь по схеме'}"
    if v == "minimum":
        return f"значение {inst} меньше {e.validator_value}"
    if v == "exclusiveMinimum":
        return f"значение {inst} — нужно больше {e.validator_value}"
    if v == "maximum":
        return f"значение {inst} больше {e.validator_value}"
    if v == "multipleOf":
        return (f"значение {inst} — не через {e.validator_value}: столбец — целым числом, просвет между столбцами — "
                "половиной")
    if v == "not" and isinstance(inst, dict) and inst.get("type") in FORBIDDEN:
        bad = [k for k in FORBIDDEN[inst["type"]] if k in inst]
        return (f"у узла типа «{TYPE_WORD[inst['type']]}» ({inst['type']}) не бывает полей "
                f"{', '.join(bad)} — уберите их или смените type")
    if v == "not" and isinstance(inst, dict) and "rows" in list(e.absolute_path):
        sp = list(e.schema_path)
        branch = sp[sp.index("allOf") + 1] if "allOf" in sp else None
        if branch == 0:
            bad = " и ".join(k for k in ("to", "label") if k in inst) or "to"
            return (f"у строки таблицы решений точки не бывает {bad} — строка точки даёт вердикт (verdict) и никуда не "
                    f"ведёт, ветки с подписью у неё нет: уберите {bad} или сделайте узел триггером")
        if branch == 1:
            return ("у строки таблицы решений триггера не бывает verdict — строка триггера и есть ветка в узел (to): "
                    "уберите verdict или сделайте узел точкой")
    return e.message


def schema_at(kind: str, pointer: str):
    """Узел схемы kind по указателю «#/…»: по нему selftest сверяет списки утилиты со схемой."""
    node = validator(kind).schema
    for part in pointer.removeprefix("#/").split("/"):
        node = node[int(part)] if isinstance(node, list) else node[part]
    return node


def schema_errors(kind: str, data):
    """→ [(путь, сообщение)] по схеме kind (map · prep · view); у подготовки и вида ещё даты at по календарю: образец
    схемы держит только форму."""
    errs = sorted(validator(kind).iter_errors(data), key=lambda e: [str(p) for p in e.absolute_path])
    out = []
    for e in errs:
        path = list(e.absolute_path)
        if kind == "prep" and list(e.schema_path)[:1] == ["then"]:     # условие статуса в корне схемы
            key = required_name(e) if e.validator == "required" else path[0]
            out.append(([key], ready_message(key, data["status"]["state"])))
        else:
            out.append((path, schema_message(e)))
    return out + (ctx.bad_times(data) if kind in ("prep", "view") else [])


def prep_gaps(prep: dict) -> list[str]:
    """Без чего PDF не собрать при любом статусе: участники и вопросы — те же ключи, что в условии схемы (then)."""
    return [f"{key}: нет {READY_PART[key][0]} — {READY_PART[key][1]}"
            for key in validator("prep").schema["then"]["required"] if not as_list(prep.get(key))]


_FIELDS = {}


def element_fields(kind: str) -> list[str]:
    """Поля первого уровня элемента по схеме (поле field записей общего контекста): у карты целиком — поля паспорта,
    линии и легенда, у подготовки — ключи корня prep.yaml, у части карты — ключи её определения в map.schema.json."""
    if kind not in _FIELDS:
        if kind == "prep":
            props = list(validator("prep").schema.get("properties", {}))
        else:
            props = list(validator("map").schema.get("$defs", {}).get(SCHEMA_DEF[kind], {}).get("properties", {}))
            if kind == "map":
                props += [k for k in MAP_PARTS if k not in props]
        _FIELDS[kind] = props
    return list(_FIELDS[kind])


# ------------------------------------------------------------------ модель карты

@dataclass
class Link:
    src: str | None
    dst: str | None
    type: str                     # ток · взаимодействие
    dashed: bool = False          # штриховая линия тока: переход пока не обеспечен
    back: bool = False
    sync: bool = False            # синхронное взаимодействие; иначе — направленное
    label: str = ""
    channel: str | None = None
    delay: dict | None = None
    idx: int | None = None        # место в links; у ветки таблицы решений — None
    implicit: bool = False        # ветка строки таблицы решений триггера

    @property
    def flow(self) -> bool:
        return self.type == "ток"

    @property
    def interaction(self) -> bool:
        return self.type == "взаимодействие"

    @property
    def ref(self) -> str:
        return f"{self.src}→{self.dst}"


class Model:
    """Карта, приведённая к безопасной форме: правила и сборка не падают на битых данных."""

    def __init__(self, data):
        d = as_dict(data)
        self.data = d
        self.passport = as_dict(d.get("map"))

        def coll(key):
            return [x for x in as_list(d.get(key)) if isinstance(x, dict)]

        self.lanes, self.stages, self.channels = coll("lanes"), coll("stages"), coll("channels")
        self.nodes, self.zones, self.corridors, self.legend = coll("nodes"), coll("zones"), coll("corridors"), \
            coll("legend")
        self.lane, self.channel, self.node, self.pos = {}, {}, {}, {}
        for x in self.lanes:
            self.lane.setdefault(sid(x.get("id")), x)
        for x in self.channels:
            self.channel.setdefault(sid(x.get("id")), x)
        for k, x in enumerate(self.nodes):
            i = sid(x.get("id"))
            if i is not None and i not in self.node:
                self.node[i], self.pos[i] = x, k
        self.links: list[Link] = []
        for k, x in enumerate(as_list(d.get("links"))):
            if not isinstance(x, dict):
                continue
            self.links.append(Link(
                src=sid(x.get("from")), dst=sid(x.get("to")), type=x.get("type") if isinstance(x.get("type"), str)
                else "", dashed=x.get("style") == "штриховая", back=x.get("back") is True,
                sync=x.get("direction") == "синхронное", label=txt(x.get("label")),
                channel=sid(x.get("channel")), delay=x.get("delay") if isinstance(x.get("delay"), dict) else None,
                idx=k))
        have = {(x.src, x.dst) for x in self.links if x.flow}
        for n in self.nodes:            # строки таблицы решений — ветки триггера, если линии к цели ещё нет
            if n.get("type") != "trigger":
                continue
            nid = sid(n.get("id"))
            for r in as_list(as_dict(n.get("table")).get("rows")):
                to = sid(as_dict(r).get("to"))
                if nid is None or to is None or (nid, to) in have:
                    continue
                have.add((nid, to))
                cells = [c for c in texts(as_dict(r).get("cells")) if c not in EMPTY_CELLS]
                label = txt(as_dict(r).get("label")) or " · ".join(cells)     # подпись строки — подпись её ветки
                self.links.append(Link(src=nid, dst=to, type="ток", label=label, implicit=True))
        self.out, self.inc = {}, {}
        for x in self.links:
            self.out.setdefault(x.src, []).append(x)
            self.inc.setdefault(x.dst, []).append(x)

    def rows_of(self, lane_id) -> list[str]:
        return [sid(r.get("id")) for r in as_list(as_dict(self.lane.get(lane_id)).get("rows"))
                if isinstance(r, dict) and sid(r.get("id")) is not None]

    def row(self, lane_id, row_id) -> dict:
        for r in as_list(as_dict(self.lane.get(lane_id)).get("rows")):
            if isinstance(r, dict) and sid(r.get("id")) == row_id:
                return r
        return {}

    def row_key(self, n: dict):
        """Ряд узла: (дорожка, ряд); узел без row в дорожке с рядами — в первом ряду."""
        lane = sid(n.get("lane"))
        rows = self.rows_of(lane)
        return lane, sid(n.get("row")) or (rows[0] if rows else None)

    def who(self, n, case: str = "nom") -> str:
        """Узел словами: «точка 8 «Освобождение слота»»; case — nom, gen (от точки…), dat (к точке…)."""
        if not isinstance(n, dict):
            n = self.node.get(n, {"id": n})
        nid, name = sid(n.get("id")) or "?", txt(n.get("name"))
        word = TYPE_CASES.get(n.get("type"), TYPE_CASES[None])[("nom", "gen", "dat").index(case)]
        return f"{word} {nid} «{name}»" if name else f"{word} {nid}"

    def name(self, nid) -> str:
        return txt(as_dict(self.node.get(nid)).get("name"))

    def lane_name(self, lane) -> str:
        if not isinstance(lane, dict):
            lane = self.lane.get(lane, {"id": lane})
        return txt(lane.get("name")) or sid(lane.get("id")) or "?"

    def channel_name(self, cid) -> str:
        return txt(as_dict(self.channel.get(cid)).get("name")) or str(cid)

    def ref_holders(self):
        """Сущности со связями в порядке файла: (вид, сущность, места, id узла, связи). Вид — map, lane, channel, node,
        participant; места — что сущность держит по таблице связей: у актора и его ключевых точек их больше."""
        out = [("map", self.passport, {"map"}, None, as_list(self.passport.get("refs")))]
        for lane in self.lanes:
            places = {"lane"} | ({"actor"} if lane.get("kind") == "актор" else set())
            out.append(("lane", lane, places, None, as_list(lane.get("refs"))))
        for c in self.channels:
            out.append(("channel", c, {"channel"}, None, as_list(c.get("refs"))))
        for n in self.nodes:
            nid = sid(n.get("id"))
            actor = as_dict(self.lane.get(sid(n.get("lane")))).get("kind") == "актор"
            places = {"node"} | ({"actor-point"} if n.get("type") == "point" and actor else set())
            out.append(("node", n, places, nid, as_list(n.get("refs"))))
            for p in as_list(n.get("joint")):
                if isinstance(p, dict):
                    out.append(("participant", p, {"participant"}, nid, as_list(p.get("refs"))))
        return out

    def holder_word(self, kind: str, obj: dict, nid=None, md: bool = False) -> str:
        """Кто держит связь, словами: «паспорт» (в map.md — «карта»), «дорожка «Пациент»», «точка 2 «…»»."""
        if kind == "map":
            return "карта" if md else "паспорт"
        if kind == "lane":
            return f"дорожка «{self.lane_name(obj)}»"
        if kind == "channel":
            return f"канал «{txt(obj.get('name')) or sid(obj.get('id')) or '?'}»"
        if kind == "participant":
            return f"участник «{txt(obj.get('name')) or '?'}» совместной {self.who(nid, 'gen')}"
        return self.who(obj)

    def is_start_event(self, nid) -> bool:
        n = as_dict(self.node.get(nid))
        return n.get("type") == "event" and n.get("role") == "старт"

    def points(self):
        return [n for n in self.nodes if n.get("type") == "point"]

    @staticmethod
    def has_out(n: dict) -> bool:
        """Выход точки задан: out или вердикты её таблицы решений."""
        verdicts = [r for r in as_list(as_dict(n.get("table")).get("rows")) if txt(as_dict(r).get("verdict"))]
        return bool(item_texts(n.get("out")) or verdicts)

    def feeders(self, nid, seen=None) -> list[str]:
        """Точки своей дорожки с выходом, чей выход приходит в узел по линии тока, — напрямую или через триггеры той же
        дорожки: их выход и есть вход узла, если его вход не записан."""
        seen = set() if seen is None else seen
        if nid in seen:
            return []
        seen.add(nid)
        lane = sid(as_dict(self.node.get(nid)).get("lane"))
        out = []
        for x in self.inc.get(nid, []):
            src = self.node.get(x.src)
            if not x.flow or src is None or sid(src.get("lane")) != lane or x.src in seen:
                continue
            if src.get("type") == "point" and self.has_out(src):
                out.append(x.src)
            elif src.get("type") == "trigger":
                out += self.feeders(x.src, seen)
        return list(dict.fromkeys(out))


# ------------------------------------------------------------------ check

@dataclass
class Finding:
    map: str
    code: str
    severity: str
    message: str
    node: str | None = None
    link: str | None = None
    ref: str | None = None      # адрес элемента по канону слоёв методов (§1, §4) — ключ решения в файле находок
    field: str | None = None    # поле первого уровня, когда находка о нём одном
    file: str = "map.yaml"      # файл находки: файл карты или файл общего контекста рядом с ним
    item: str | None = None     # запись файла общего контекста: «ветка 3», «правка 5», «метка …», «находка …»


def link_src(link) -> str | None:
    """Начало линии по её записи «from→to»."""
    return link.split("→", 1)[0] if isinstance(link, str) and "→" in link else None


class Checker:
    def __init__(self, path: Path, repo: Path):
        self.path, self.repo = path, repo
        self.slug = path.parent.name
        self.items: list[Finding] = []
        self._seen = set()
        self.data, self.yaml_error = load_yaml(path)
        self.m = Model(self.data)
        self.view = None            # вид карты (map.view.yaml), прочитанный check_view
        self.under = (repo / DOCS_XPM / self.slug / "map.yaml").resolve() == path.resolve()
        self.arg = self.slug if self.under else show(path, repo)       # как назвать карту в подсказках

    # --- служебное

    def add(self, code, message, node=None, link=None, severity=None, ref=None, field=None, file=None):
        """Находка у элемента: ref — явно (дорожка, этап, канал, зона, коридор, подготовка), иначе узел, начало линии —
        линия видна у узла, откуда выходит, — или карта целиком."""
        key = (code, message, node, link, file)
        if key in self._seen:
            return
        self._seen.add(key)
        ref = ref or self.node_ref(node) or self.node_ref(link_src(link)) or self.addr("map")
        self.items.append(Finding(self.slug, code, severity or RULES[code][0], message, node, link, ref, field,
                                  file or self.path.name))

    def sibling(self, slug) -> Path:
        return self.path.parent.parent / slug

    def order(self, items):
        """Ошибки, предупреждения, подсказки; внутри — находки карты по ходу процесса, затем файлов общего контекста."""
        def key(f):
            return SEV_ORDER[f.severity], f.file != self.path.name, self.m.pos.get(f.node, -1), f.code
        return sorted(items, key=key)

    def sorted_items(self):
        return self.order(self.items)

    # --- адреса элементов и общий контекст (канон слоёв методов §1, §4)

    def addr(self, kind: str, eid=None) -> str:
        """Адрес элемента карты: xpm:<вид>:<карта>/<id>; карта целиком (и часть без id) — xpm:map:<карта>."""
        return f"xpm:map:{self.slug}" if kind == "map" or eid is None else f"xpm:{kind}:{self.slug}/{eid}"

    def node_ref(self, nid) -> str | None:
        """Адрес узла по его виду (point · trigger · event); узла нет или вид не из списка — None."""
        t = as_dict(self.m.node.get(nid)).get("type") if nid is not None else None
        return self.addr(t, nid) if t in TYPE_WORD else None

    def part_ref(self, kind: str, x) -> str:
        """Адрес части карты — дорожки, этапа, канала, зоны, коридора; без id — карта целиком."""
        return self.addr(kind, sid(as_dict(x).get("id")))

    def holder_ref(self, kind: str, obj, nid) -> tuple[str, str]:
        """Элемент и поле связи (refs): у карты, дорожки, канала и узла — их refs, у участника совместной точки — поле
        joint её узла."""
        if kind == "participant":
            return self.node_ref(nid) or self.addr("map"), "joint"
        if kind == "node":
            return self.node_ref(nid) or self.addr("map"), "refs"
        if kind in ("lane", "channel"):
            return self.part_ref(kind, obj), "refs"
        return self.addr("map"), "refs"

    def prep_path(self) -> Path | None:
        """Подготовка к сессии карты: prep.yaml ветки state карты, у примера и карты вне docs/xpm/ — рядом с картой."""
        p = self.repo / STATE_XPM / self.slug / "prep.yaml" if self.under else self.path.parent / "prep.yaml"
        return p if p.is_file() else None

    def index(self) -> dict:
        """Индекс карты для общей проверки файлов контекста (канон слоёв методов §4): {map, status, elements, links}.
        elements — {адрес: {kind, fields[, status]}}: карта целиком, её дорожки, этапы, каналы, узлы, зоны и коридоры,
        подготовка к сессии, если она есть; fields — поля первого уровня по схеме. Статус закрытия — только у карты
        целиком, из паспорта (map.status): у частей карты его нет, а status средства (means) и способа снять барьер
        (remedies) — пометка метода «есть» · «строим» · «кандидат», не закрытие. links — адреса из refs карты: записи
        других слоёв и методов, на которые она ссылается. Карта не читается или не словарь — индекс пуст: по нему
        общая проверка и слияние приняли бы записи живых элементов за записи удалённых."""
        if self.yaml_error or not isinstance(self.data, dict):
            return {}
        m = self.m
        status = known(m.passport.get("status"), STATUS, "draft")
        els = {self.addr("map"): {"kind": "map", "fields": element_fields("map"), "status": status}}
        for coll in ("lanes", "stages", "channels"):
            for x in getattr(m, coll):
                if sid(x.get("id")) is not None:
                    kind = ENTITY_KIND[coll]
                    els.setdefault(self.part_ref(kind, x), {"kind": kind, "fields": element_fields(kind)})
        for n in m.nodes:
            t, nid = n.get("type"), sid(n.get("id"))
            if t in TYPE_WORD and nid is not None:
                els.setdefault(self.addr(t, nid), {"kind": t, "fields": element_fields(t)})
        for coll in ("zones", "corridors"):
            for x in getattr(m, coll):
                if sid(x.get("id")) is not None:
                    kind = ENTITY_KIND[coll]
                    els.setdefault(self.part_ref(kind, x), {"kind": kind, "fields": element_fields(kind)})
        if self.prep_path():
            els[f"xpm:prep:{self.slug}"] = {"kind": "prep", "fields": element_fields("prep")}
        links = {r["ref"] for _, _, _, _, refs in m.ref_holders() for r in refs
                 if isinstance(r, dict) and isinstance(r.get("ref"), str) and ADDRESS.match(r["ref"])}
        return {"map": self.addr("map"), "status": status, "elements": els, "links": sorted(links)}

    def with_context(self, items: list[Finding]) -> tuple[list[Finding], int]:
        """Решения человека по машинным находкам и общая проверка файлов общего контекста рядом с картой (канон слоёв
        методов §4): предупреждения и подсказки, решённые «принята» или «ложная» в файле находок карты (audit: xpm.py,
        lens: check), не показываются и не считаются; на ошибке и на правиле с признаком act (ACTS) решение не
        действует — рядом с находкой CTX-A02; комментарии, журнал правок, метки и находки проверяет общая проверка по
        индексу карты — коды CTX-…; карта не читается — по тому, что выводится без индекса. → (находки, сколько
        решённых не показано)."""
        kept, extra = ctx.apply_decisions(items, self.path, TOOL, acts=ACTS)
        hidden = len(items) - len(kept)
        index = {self.path.name: self.index()} if isinstance(self.data, dict) and not self.yaml_error else None
        unread = {self.path.name} if self.yaml_error else ()     # эту ошибку уже назвала XPM-SCHEMA — CTX-F04 о ней нет
        for f in ctx.check_folder(self.path.parent, index, reported=unread) + extra:
            kept.append(Finding(self.slug, f.code, f.severity, f.message, file=f.file, item=f.item))
        return self.order(kept), hidden

    def check_prep(self):
        """Подготовка к сессии: читается строго, проходит схему, map — эта карта. Файл свой, поэтому она проверяется и у
        карты, которая не прочиталась."""
        p = self.prep_path()
        if p is None:
            return

        def add(message, field=None):
            self.add("PREP-SCHEMA", message, ref=f"xpm:prep:{self.slug}", field=field, file=p.name)

        data, err = load_yaml(p)
        if err or not isinstance(data, dict):
            add(f"{p.name} {err or 'пуст или не словарь — нужна подготовка по схеме prep.schema.json'}")
            return
        errs = schema_errors("prep", data)
        for path, msg in errs:
            add(f"{fmt_path(path)}: {msg}", path[0] if path and isinstance(path[0], str) else None)
        own = data.get("map")
        if isinstance(own, str) and own != self.slug and not any(path[:1] == ["map"] for path, _ in errs):
            add(f"map: подготовка карты «{own}» лежит у карты «{self.slug}» — измените map или перенесите файл", "map")

    def view_path(self) -> Path:
        """Вид карты — закрепления раскладки рядом с картой: map.view.yaml у map.yaml."""
        return self.path.with_name(f"{self.path.stem}.view.yaml")

    def check_view(self):
        """Вид карты, если он есть: читается строго, проходит схему, map — эта карта. Файл свой, поэтому он проверяется
        и у карты, которая не прочиталась; закрепления по карте сверяет v01 — только у прочитанного вида."""
        p = self.view_path()
        if not p.is_file():
            return

        def add(message):
            self.add("VIEW-SCHEMA", message, file=p.name)

        data, err = load_yaml(p)
        if err or not isinstance(data, dict):
            add(f"{p.name} {err or 'пуст или не словарь — нужен вид по схеме view.schema.json'}")
            return
        errs = schema_errors("view", data)
        for path, msg in errs:
            add(f"{fmt_path(path)}: {msg}")
        own = data.get("map")
        if isinstance(own, str) and own != self.addr("map") and not any(path[:1] == ["map"] for path, _ in errs):
            add(f"map: вид карты «{own}» лежит у карты «{self.addr('map')}» — измените map или перенесите файл")
        self.view = data

    def run(self) -> list[Finding]:
        self.check_prep()
        self.check_view()
        if self.yaml_error:
            self.add("XPM-SCHEMA", f"map.yaml {self.yaml_error}")
            return self.sorted_items()
        if not isinstance(self.data, dict):
            self.add("XPM-SCHEMA", "map.yaml пуст или не словарь — нужна карта по схеме map.schema.json "
                                   "(заготовка — xpm.py new)")
            return self.sorted_items()
        self.schema()
        for rule in (self.s01, self.s02, self.s03, self.s04, self.s06, self.s07_s08, self.s09, self.s13, self.s14,
                     self.s15, self.c01, self.c02, self.c05, self.c06, self.c07, self.c08, self.c21, self.f01, self.f02,
                     self.f03, self.f04, self.f05, self.f06, self.f08, self.f09, self.f10, self.f11, self.f12, self.f13,
                     self.f14, self.l01_l02, self.l03, self.l05, self.v01):
            rule()
        return self.sorted_items()

    def broken(self) -> str | None:
        """Почему индекс карты вышел бы неполным: map.yaml не читается, не словарь или не проходит схему; None — карта
        цела. Такой карте index --json отдаёт пустой индекс."""
        if self.yaml_error:
            return self.yaml_error
        if not isinstance(self.data, dict):
            return "пуст или не словарь"
        return "не проходит схему map.schema.json" if schema_errors("map", self.data) else None

    def schema(self):
        for path, msg in schema_errors("map", self.data):
            node, link, ref, field = self.schema_place(path)
            self.add("XPM-SCHEMA", f"{fmt_path(path)}: {msg}", node=node, link=link, ref=ref, field=field)

    def schema_place(self, path) -> tuple:
        """Элемент находки схемы по пути в файле — (узел, линия, адрес, поле): узел, линия, часть карты с id или карта
        целиком; поле — ключ первого уровня элемента."""
        head = path[0] if path else None
        i = path[1] if len(path) >= 2 and isinstance(path[1], int) else None
        sub = path[2] if len(path) >= 3 and isinstance(path[2], str) else None
        if head == "map":
            return None, None, None, path[1] if len(path) >= 2 and isinstance(path[1], str) else None
        if head in MAP_PARTS and head != "links":
            return None, None, None, head
        items = as_list(self.data.get(head)) if head else []
        if i is None or i >= len(items):
            return None, None, None, head if head in MAP_PARTS else None
        x = as_dict(items[i])
        if head == "nodes":
            return sid(x.get("id")), None, None, sub
        if head == "links":
            return None, f"{sid(x.get('from'))}→{sid(x.get('to'))}", None, None
        if head in ENTITY_KIND and sid(x.get("id")) is not None:
            return None, None, self.part_ref(ENTITY_KIND[head], x), sub
        return None, None, None, None

    # --- структура

    def s01(self):
        p = self.m.passport
        b = as_dict(p.get("boundary"))
        fields = (
            ("name", "название процесса", p.get("name"), "назовите процесс"),
            ("system", "целевая система", p.get("system"),
             "опишите деятельность вокруг процесса целиком, а не одно приложение"),
            ("purpose", "цель картирования", p.get("purpose"), "напишите, зачем нужна карта и что по ней решат"),
            ("position", "мыслительная позиция", p.get("position"),
             "запишите, как кто смотрим на процесс — со стороны, а не изнутри"),
            ("modality", "модальность", p.get("modality"), "выберите: как есть, как будет или гибрид"),
            ("boundary.start", "граница — начало", b.get("start"), "запишите, с чего процесс начинается"),
            ("boundary.end", "граница — конец", b.get("end"), "запишите, чем процесс кончается"),
            ("authors", "авторы", p.get("authors"), "перечислите, кто строит карту"),
        )
        for key, label, val, fix in fields:
            if empty(val):
                self.add("XPM-S01", f"паспорт: не заполнено поле «{label}» ({key}) — {fix}", field=key.split(".")[0])

    def s02(self):
        lanes = self.m.lanes
        if not any(x.get("kind") == "актор" for x in lanes):
            self.add("XPM-S02", "на карте нет актора (kind: актор) — без того, кто волен сойти с пути, карта "
                                "описывает механизм, а не опыт: добавьте дорожку актора и поставьте её наверх — "
                                "потребителя, получателя главной ценности или того, кто стартует процесс; у "
                                "внутреннего процесса это служащий, чья воля важна")
        for i, lane in enumerate(lanes):
            if lane.get("kind") != "агент":
                continue
            actors = [self.m.lane_name(x) for x in lanes[i + 1:] if x.get("kind") == "актор"]
            if actors:
                self.add("XPM-S02", f"дорожка-агент «{self.m.lane_name(lane)}» стоит выше "
                                    f"{plural(len(actors), 'актора ', 'акторов ', 'акторов ')}"
                                    f"{', '.join(f'«{x}»' for x in actors)} — поднимите актора наверх: каждая "
                                    "следующая дорожка обслуживает ту, что выше", ref=self.part_ref("lane", lane))

    def s03(self):
        m = self.m
        for coll, key, word in ((m.lanes, "lanes", "дорожек"), (m.nodes, "nodes", "узлов"),
                                (m.channels, "channels", "каналов"), (m.stages, "stages", "этапов"),
                                (m.zones, "zones", "зон"), (m.corridors, "corridors", "коридоров")):
            seen = Counter(sid(x.get("id")) for x in coll if sid(x.get("id")) is not None)
            for i, c in seen.items():
                if c > 1:
                    self.add("XPM-S03", f"id «{i}» повторяется у {word} {c} {plural(c, 'раз', 'раза', 'раз')} — дайте "
                                        "каждому свой id: по id на них ссылаются линии, этапы и зоны",
                             node=i if coll is m.nodes else None,
                             ref=None if coll is m.nodes else self.addr(ENTITY_KIND[key], i))

        def no_channel(where, cid, node=None, link=None, ref=None, field=None):
            if cid is not None and cid not in m.channel:
                self.add("XPM-S03", f"{where}: канала «{cid}» нет в channels — измените id или добавьте канал",
                         node=node, link=link, ref=ref, field=field)

        for lane in m.lanes:
            rows = [as_dict(r) for r in as_list(lane.get("rows"))]
            ref = self.part_ref("lane", lane)
            for r, c in Counter(sid(r.get("id")) for r in rows if sid(r.get("id")) is not None).items():
                if c > 1:
                    self.add("XPM-S03", f"дорожка «{m.lane_name(lane)}»: ряд «{r}» повторяется — дайте рядам "
                                        "разные id", ref=ref, field="rows")
            for r in rows:
                no_channel(f"ряд «{sid(r.get('id'))}» дорожки «{m.lane_name(lane)}»", sid(r.get("channel")), ref=ref,
                           field="rows")

        for n in m.nodes:
            nid, w = sid(n.get("id")), m.who(n)
            lane = sid(n.get("lane"))
            if lane is not None and lane not in m.lane:
                self.add("XPM-S03", f"{w}: дорожки «{lane}» нет — измените lane узла или добавьте дорожку", node=nid,
                         field="lane")
            row = sid(n.get("row"))
            if row is not None and lane in m.lane and row not in m.rows_of(lane):
                self.add("XPM-S03", f"{w}: у дорожки «{m.lane_name(lane)}» нет ряда «{row}» — измените row или "
                                    "добавьте ряд в rows дорожки", node=nid, field="row")
            for c in as_list(n.get("channels")):
                no_channel(w, sid(c), node=nid, field="channels")
            for key, word in (("in", "вход"), ("out", "выход"), ("means", "средство")):
                for a in as_list(n.get(key)):
                    if isinstance(a, dict):
                        no_channel(f"{w}, {word} «{short(a.get('text'), 40)}»", sid(a.get("channel")), node=nid,
                                   field=key)
            att = sid(n.get("attach"))
            if att is not None and att not in m.node:
                self.add("XPM-S03", f"{w}: веха пристыкована к узлу «{att}», которого нет — измените attach",
                         node=nid, field="attach")
            for r in as_list(as_dict(n.get("table")).get("rows")):
                to = sid(as_dict(r).get("to"))
                if to is not None and to not in m.node:
                    self.add("XPM-S03", f"{w}: строка таблицы решений ведёт в узел «{to}», которого нет — "
                                        "измените to строки", node=nid, field="table")
            sub = n.get("map")
            if isinstance(sub, str) and sub and not (self.sibling(sub) / "map.yaml").is_file():
                self.add("XPM-S03", f"{w}: вложенной карты «{sub}» нет — нет файла "
                                    f"{show(self.sibling(sub) / 'map.yaml', self.repo)}: добавьте карту (xpm.py new) "
                                    "или измените map", node=nid, field="map")

        for s in m.stages:
            fr = sid(s.get("from"))
            if fr is not None and fr not in m.node:
                self.add("XPM-S03", f"этап «{txt(s.get('name')) or sid(s.get('id'))}»: узла «{fr}» нет — измените "
                                    "from этапа", ref=self.part_ref("stage", s), field="from")
        for x in m.links:
            if x.implicit:
                continue
            for end, key in ((x.src, "from"), (x.dst, "to")):
                if end is not None and end not in m.node:
                    self.add("XPM-S03", f"линия {x.src} → {x.dst}: узла «{end}» нет — измените {key} линии",
                             link=x.ref)
            no_channel(f"линия {x.src} → {x.dst}", x.channel, link=x.ref)
        self.s03_duplicates()
        for z in m.zones:
            zw, ref = f"{known(z.get('kind'), ZONE_KIND, 'зона')} «{sid(z.get('id'))}»", self.part_ref("zone", z)
            for key in ("from", "to"):
                v = sid(z.get(key))
                if v is not None and v not in m.node:
                    self.add("XPM-S03", f"{zw}: узла «{v}» нет — измените {key} зоны", ref=ref, field=key)
            for ln in as_list(z.get("lanes")):
                if sid(ln) not in m.lane:
                    self.add("XPM-S03", f"{zw}: дорожки «{sid(ln)}» нет — измените lanes зоны", ref=ref, field="lanes")
        for k in m.corridors:
            for key in ("from", "to", "event"):
                v = sid(k.get(key))
                if v is not None and v not in m.node:
                    self.add("XPM-S03", f"коридор «{sid(k.get('id'))}»: узла «{v}» нет — измените {key} коридора",
                             ref=self.part_ref("corridor", k), field=key)

    def s03_duplicates(self):
        """Между парой узлов — одна линия: повтор линии тока в ту же сторону, второе взаимодействие той же пары (в любую
        сторону — это один контакт) и линия тока вместе со взаимодействием на одной паре."""
        m = self.m
        own = [x for x in m.links if not x.implicit and x.src is not None and x.dst is not None]
        flows = Counter((x.src, x.dst) for x in own if x.flow)
        for (a, b), c in flows.items():
            if c > 1:
                self.add("XPM-S03", f"линия тока {a} → {b} повторяется {c} {plural(c, 'раз', 'раза', 'раз')} — между "
                                    "парой узлов в одну сторону идёт одна линия: оставьте одну, подпись и вид "
                                    "соберите в ней", link=f"{a}→{b}")
        pairs = Counter(frozenset((x.src, x.dst)) for x in own if x.interaction)
        for pair, c in pairs.items():
            if c > 1:
                a, b = sorted(pair) if len(pair) == 2 else (next(iter(pair)),) * 2
                self.add("XPM-S03", f"взаимодействие {a} ⋮ {b} нарисовано {c} {plural(c, 'раз', 'раза', 'раз')} — "
                                    "встреча пары точек — один контакт: оставьте одну линию — синхронную, если "
                                    "участники вместе; ответ, который приходит позже, — своей точкой",
                         link=f"{a}→{b}")
        flow_pairs = {frozenset(p) for p in flows}
        for pair in pairs:
            if pair in flow_pairs and len(pair) == 2:
                a, b = sorted(pair)
                self.add("XPM-S03", f"между {a} и {b} и линия тока, и взаимодействие — выберите одно: встретились "
                                    "участники — взаимодействие, передали ход без встречи — линия тока",
                         link=f"{a}→{b}")

    def s04(self):
        for lane in self.m.lanes:
            if lane.get("form") == "машина" and lane.get("external") is not True:
                self.add("XPM-S04", f"дорожка «{self.m.lane_name(lane)}» — машина (form: машина) и не помечена "
                                    "внешней — разрабатываемую систему на дорожку не ставят: опишите её в каналах, "
                                    "средствах, входах и выходах и действиях точек; дорожка остаётся внешнему "
                                    "сервису или API, который не меняем (external: true)",
                         ref=self.part_ref("lane", lane))

    def s06(self):
        """Взаимодействие — стык разных участников в одной ситуации: оба конца — ключевые точки, дорожки разные."""
        m = self.m
        for x in m.links:
            if not x.interaction:
                continue
            a, b = m.node.get(x.src), m.node.get(x.dst)
            if a is None or b is None:
                continue
            not_points = [n for n in (a, b) if n.get("type") != "point"]
            if not_points:
                what = " и ".join(m.who(n) for n in not_points)
                self.add("XPM-S06", f"взаимодействие {x.src} ⋮ {x.dst}: конец — {what}, а взаимодействие связывает "
                                    "ключевые точки — событие и триггер правят током через линии тока, а сигнал "
                                    "участнику идёт из точки того, кто его посылает: проведите линию из точки или "
                                    "сделайте её линией тока", link=x.ref)
                continue
            la = sid(a.get("lane"))
            if la is not None and la == sid(b.get("lane")):
                self.add("XPM-S06", f"взаимодействие {x.src} ⋮ {x.dst} связывает точки одной дорожки "
                                    f"«{m.lane_name(la)}» — взаимодействие идёт между разными участниками: смена "
                                    "ряда или канала у одного участника — линия тока (type: ток)", link=x.ref)

    def s07_s08(self):
        """Нужен только вход: входящая линия любого рода (и синхронное взаимодействие с любой стороны), связь от
        старт-события или edge: начало. Выход не нужен — точка без исходящих линий обычный конец ветки; edge:
        продолжение значит лишь, что карта здесь обрезана, а процесс идёт дальше. Точка без единой линии — висячая."""
        m = self.m
        for n in m.points():
            nid = sid(n.get("id"))
            if nid is None:
                continue
            ins, outs = m.inc.get(nid, []), m.out.get(nid, [])
            sync = [x for x in ins + outs if x.interaction and x.sync]
            has_in = n.get("edge") == "начало" or bool(ins) or bool(sync)
            w = m.who(n)
            if not ins and not outs:
                self.add("XPM-S07", f"{w}: висячая точка — к ней не подходит и от неё не отходит ни одной линии: "
                                    "непонятно, что её запускает и как она связана с ходом процесса — свяжите её "
                                    "линией тока или взаимодействием, а лишнюю точку уберите", node=nid)
            elif not has_in:
                self.add("XPM-S07", f"{w}: нет входа — в точку не входит ни одна линия, нет связи от старт-события и "
                                    "границы edge: начало: непонятно, что её запускает — свяжите линией, добавьте "
                                    "старт-событие или отметьте edge: начало, если процесс входит в карту здесь",
                         node=nid)
            both = ins + outs
            if any(x.interaction for x in both) and not any(x.flow for x in both):
                self.add("XPM-S08", f"{w}: у точки только линии взаимодействия, линий тока нет — не видна "
                                    "последовательность участника: свяжите точки дорожки линиями тока", node=nid)

    def s09(self):
        pair = self.m.passport.get("pair")
        if not (isinstance(pair, str) and pair):
            return
        f = self.sibling(pair) / "map.yaml"
        if not f.is_file():
            self.add("XPM-S09", f"паспорт: парной карты «{pair}» нет — нет файла {show(f, self.repo)}: переход «как "
                                "есть → как будет» не прослеживается — добавьте её (xpm.py new) или измените pair",
                     field="pair")
            return
        data, err = load_yaml(f)
        theirs = as_dict(as_dict(data).get("map")).get("modality")
        mine = self.m.passport.get("modality")
        if not err and mine and theirs == mine:
            self.add("XPM-S09", f"паспорт: парная карта «{pair}» той же модальности — «{mine}»: пара — это как есть "
                                "и как будет — измените pair или модальность одной из карт", field="pair")

    def s13(self):
        """Машинная половина S13: точка с основанием «контакт» без взаимодействия и без отметки совместной точки —
        вторая сторона встречи на карте не нарисована. Остальное — луч; решение «принята» — когда вторая сторона в цель
        карты не входит."""
        m = self.m
        for n in m.points():
            nid = sid(n.get("id"))
            if nid is None or n.get("basis") != "контакт" or as_list(n.get("joint")):
                continue
            if not any(x.interaction for x in m.inc.get(nid, []) + m.out.get(nid, [])):
                self.add("XPM-S13", f"{m.who(n)}: основание — контакт, а второй стороны встречи на карте нет — ни "
                                    "взаимодействия, ни отметки совместной точки: не видно, что она делает и получает "
                                    "в этой ситуации — у стороны с дорожкой поставьте её точку и свяжите синхронным "
                                    "взаимодействием, участника одной-двух точек отметьте совместным (joint); если "
                                    "вторая сторона в цель карты не входит, оставьте как есть", node=nid)

    def s14(self):
        """Основание у каждой точки: по контакту видно, где участники встречаются. Одна находка на карту — у всех точек
        сразу, поэтому решением её не закрывают (ACT)."""
        pts = [n for n in self.m.points() if sid(n.get("id")) is not None]
        miss = [sid(n.get("id")) for n in pts if not known(n.get("basis"), NODE_BASIS)]
        if miss:
            shown = ", ".join(miss[:8]) + (" …" if len(miss) > 8 else "")
            self.add("XPM-S14", f"у {len(miss)} из {len(pts)} {plural(len(pts), 'точки', 'точек', 'точек')} нет "
                                f"основания (basis) — {shown}: не различить, где участники встречаются, решают и "
                                "меняют, и встречу без второй стороны (XPM-S13) не найти — запишите каждой точке "
                                "основание: контакт, решение или изменение")

    def s15(self):
        """Участник одной-двух точек — отметка совместной точки, а не дорожка; дорожку оставляют ради опыта в цели
        карты: барьеры в её точках — дыра, которую закроем. У актора — не находка."""
        m = self.m
        pts = m.points()
        for lane in m.lanes:
            lid = sid(lane.get("id"))
            if lane.get("kind") != "агент" or lid is None:
                continue
            own = [n for n in pts if sid(n.get("lane")) == lid]
            if not 1 <= len(own) <= 2 or any(as_list(n.get("barriers")) for n in own):
                continue
            k = len(own)
            self.add("XPM-S15", f"дорожка «{m.lane_name(lane)}»: {k} {plural(k, 'точка', 'точки', 'точек')}, барьеров "
                                f"в {'ней' if k == 1 else 'них'} нет — дорожка занимает высоту карты ради одной-двух "
                                "точек: участника отметьте на точке того, кто ведёт ситуацию (joint), с коротким "
                                "именем роли; если опыт роли входит в цель карты, оставьте дорожку",
                     ref=self.part_ref("lane", lane))

    # --- смысловые эвристики по форме

    def c01(self):
        """Глагол в начале имени точки на любой дорожке; исключение — мысль потребителя: «!» или «?», начало вроде
        «Хочу», «Мне», имя в кавычках."""
        m = self.m
        for n in m.points():
            name = txt(n.get("name"))
            if not name or "!" in name or "?" in name or name[0] in "«\"„“'":
                continue
            mt = re.match(r"[\s(]*([А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)?)", name)
            if not mt:
                continue
            word = mt.group(1)
            w = word.lower().replace("ё", "е")
            if w in THOUGHT_START or w in NOT_VERB or w.endswith("сть") or w.endswith("дцать"):
                continue
            if VERB_TAIL.search(w) or w in FINITE_VERBS:
                self.add("XPM-C01", f"{m.who(n)}: имя начинается с глагола «{word}» — точка-операция дробит карту: "
                                    "назовите точку отглагольным существительным, а действия перенесите в actions; "
                                    "мысль потребителя пишут с «!» или в кавычках", node=sid(n.get("id")), field="name")

    def c02(self):
        m = self.m
        pats = []
        for c in m.channels:
            cname = txt(c.get("name"))
            words = re.findall(f"[{LETTER}]+", cname.lower().replace("ё", "е"))
            if not words:
                continue
            ends = "(?:" + "|".join(sorted(CASE_ENDINGS, key=len, reverse=True)) + ")"
            parts = [re.escape(_stem(w)) + ends for w in words]
            pats.append((cname, re.compile(f"(?<![{LETTER}])" + r"[\s-]+".join(parts) + f"(?![{LETTER}])")))
        for n in m.points():
            name = txt(n.get("name")).lower().replace("ё", "е")
            for cname, rx in pats:
                if rx.search(name):
                    self.add("XPM-C02", f"{m.who(n)}: в имени — канал «{cname}» — точка одного канала дробится, когда "
                                        "каналов много: обобщите имя, а канал перенесите в channels точки",
                             node=sid(n.get("id")), field="name")
                    break

    def c05(self):
        """Вход и выход точки обязательны. Вход задан, если записан in или в точку по линии тока приходит выход точки
        своей дорожки (напрямую или через её триггер); вход по взаимодействию, от события, границы или из чужой
        дорожки — у каждой стороны свой и пишется явно. Выход — out или вердикты таблицы решений."""
        m = self.m
        for n in m.points():
            nid = sid(n.get("id"))
            no_in = not item_texts(n.get("in")) and not m.feeders(nid)
            no_out = not m.has_out(n)
            if no_in and no_out:
                self.add("XPM-C05", f"{m.who(n)}: не заполнены вход (in) и выход (out) — непонятно, с чем точка "
                                    "начинается и что даёт следующей: допишите, что есть у участника до точки и что "
                                    "получается в ней", node=nid)
            elif no_out:
                self.add("XPM-C05", f"{m.who(n)}: не заполнен выход (out) и нет вердиктов таблицы решений — "
                                    "непонятно, что точка даёт следующей: допишите выход", node=nid, field="out")
            elif no_in:
                self.add("XPM-C05", f"{m.who(n)}: не заполнен вход (in), а по линии тока своей дорожки выход другой "
                                    "точки в неё не приходит — непонятно, с чем точка начинается: допишите вход; у "
                                    "сторон встречи он свой", node=nid, field="in")

    def c06(self):
        for n in self.m.nodes:
            for b in as_list(n.get("barriers")):
                b = as_dict(b)
                if not item_texts(b.get("remedies")):
                    self.add("XPM-C06", f"{self.m.who(n)}: у барьера «{short(b.get('text'), 60)}» нет средств "
                                        "(remedies) — запишите средство, даже если решать пока нельзя: к барьеру со "
                                        "средством вернутся; решения нет — средством-задачей", node=sid(n.get("id")),
                             field="barriers")

    def c07(self):
        for n in self.m.points():
            if n.get("control") == "вне контроля" and not txt(n.get("control_reason")):
                self.add("XPM-C07", f"{self.m.who(n)}: точка вне контроля (control: вне контроля) без причины — "
                                    "допишите control_reason: почему не можем или не намерены влиять на ближайшем "
                                    "шаге",
                         node=sid(n.get("id")), field="control_reason")

    def c08(self):
        pos = norm(self.m.passport.get("position"))
        if not pos:
            return
        for lane in self.m.lanes:
            if lane.get("kind") == "актор" and pos == norm(lane.get("name")):
                self.add("XPM-C08", f"паспорт: мыслительная позиция совпадает с актором «{self.m.lane_name(lane)}» "
                                    "— составитель смотрит изнутри процесса и действует, а не наблюдает: запишите "
                                    "позицию со стороны — как кто смотрим (например, руководитель сервиса)",
                         field="position")

    def c21(self):
        """Канал у каждого узла — точки, триггера и события: под знаком видно, каким путём идёт шаг, приходит сигнал и
        где решают развилку. Одна находка на карту — у всех узлов сразу, поэтому решением её не закрывают (ACT)."""
        nodes = [n for n in self.m.nodes if n.get("type") in TYPE_WORD and sid(n.get("id")) is not None]
        miss = [sid(n.get("id")) for n in nodes if not any(sid(c) is not None for c in as_list(n.get("channels")))]
        if miss:
            shown = ", ".join(miss[:8]) + (" …" if len(miss) > 8 else "")
            self.add("XPM-C21", f"у {len(miss)} из {len(nodes)} {plural(len(nodes), 'узла', 'узлов', 'узлов')} нет "
                                f"канала (channels) — {shown}: без подробностей под знаком не видно, каким путём идёт "
                                "шаг, приходит сигнал и где решают развилку — запишите каждому узлу канал: у точки — "
                                "где идёт шаг, у события — путь сигнала, у триггера — где решают вопрос; канал "
                                "неизвестен — вопрос на сессию")

    # --- форма линий и узлов

    def f01(self):
        m = self.m
        for n in m.nodes:
            if n.get("type") != "trigger":
                continue
            nid, w = sid(n.get("id")), m.who(n)
            if "?" not in txt(n.get("name")):
                self.add("XPM-F01", f"{w}: в имени нет вопроса — триггер называют вопросом с ответами на ветках; если "
                                    "это не выбор, а мгновенное изменение, смените type на event", node=nid,
                         field="name")
            outs = [x for x in m.out.get(nid, []) if x.flow]
            k = len({x.dst for x in outs})              # повтор линии к той же цели — не ветка (его ловит S03)
            if k < 2:
                self.add("XPM-F01", f"{w}: у триггера {k} {plural(k, 'исходящая линия', 'исходящие линии', 'исходящих линий')}"
                                    " тока — у развилки от двух веток: добавьте ветки или замените триггер точкой; если"
                                    " при одном ответе ничего не происходит, это тоже ветка — «Нет» к следующему шагу",
                         node=nid)
            rows = [as_dict(r) for r in as_list(as_dict(n.get("table")).get("rows"))]
            if not rows:
                for x in outs:
                    if not x.label:
                        self.add("XPM-F01", f"{w}: не подписана ветка → {x.dst} — подпишите ветки ответами («Да», "
                                            "«Нет») в label или добавьте таблицу решений (table)", node=nid,
                                 link=x.ref)
            for r in rows:
                if sid(r.get("to")) is None:
                    self.add("XPM-F01", f"{w}: строка таблицы решений «{' · '.join(texts(r.get('cells'))) or '…'}» не "
                                        "ведёт в узел — у триггера строка таблицы и есть ветка: укажите в ней to",
                             node=nid, field="table")
        for n in m.points():                        # таблица решений внутри точки — вердикты, а не ветки
            for r in [as_dict(r) for r in as_list(as_dict(n.get("table")).get("rows"))]:
                if not txt(r.get("verdict")):
                    self.add("XPM-F01", f"{m.who(n)}: строка таблицы решений «{' · '.join(texts(r.get('cells'))) or '…'}»"
                                        " без вердикта (verdict) — неясно, что решено в точке при этих условиях: "
                                        "допишите verdict", node=sid(n.get("id")), field="table")

    def f02(self):
        m = self.m
        for n in m.nodes:
            if n.get("type") != "event":
                continue
            nid, w = sid(n.get("id")), m.who(n)
            if "?" in txt(n.get("name")):
                self.add("XPM-F02", f"{w}: в имени события вопрос — событие называют в прошедшем времени; вопрос с "
                                    "ветками — это триггер (type: trigger)", node=nid, field="name")
            if n.get("role") == "старт" and not m.out.get(nid):
                self.add("XPM-F02", f"{w}: у старт-события нет исходящей линии — оно ничего не запускает: проведите "
                                    "линию к первой точке цепочки", node=nid)
            if n.get("role") == "веха" and sid(n.get("attach")) is None:
                self.add("XPM-F02", f"{w}: у вехи нет пристыковки (attach) — укажите точку, где завершились её "
                                    "операции", node=nid, field="attach")

    def f03(self):
        m = self.m
        for n in m.points():
            nid = sid(n.get("id"))
            k = len({x.dst for x in m.out.get(nid, []) if x.flow})   # повтор линии к той же цели — не ветка
            if k >= 2:
                self.add("XPM-F03", f"{m.who(n)}: {k} {plural(k, 'исходящая линия', 'исходящие линии', 'исходящих линий')}"
                                    " тока, а это не триггер — развилка без ромба двояка: если ветки на выбор по"
                                    " условию, поставьте триггер с вопросом и ветками «Да» и «Нет, …»; если идут"
                                    " параллельно, оставьте как есть", node=nid)

    def f04(self):
        for x in self.m.links:
            if x.delay is None:
                continue
            miss = [k for k in ("time", "reason") if not txt(x.delay.get(k))]
            if miss:
                what = {("time",): "не указано время (time)", ("reason",): "не указана причина (reason)",
                        ("time", "reason"): "не указаны время (time) и причина (reason)"}[tuple(miss)]
                self.add("XPM-F04", f"линия {x.src} → {x.dst}: у задержки {what} — задержка бьёт по впечатлению, её "
                                    "учитывают только со временем и причиной: допишите delay; время — только из "
                                    "источника, нет его — вопрос на сессию и белое пятно, а не догадка", link=x.ref)

    def f05(self):
        """Штрих — разрыв или ожидание, а не знак условия, и подпись говорит, что держит переход: штриховая линия тока
        без подписи, с подписью-ответом («да», «нет», «если…») без слов об ожидании или с подписью без слов ожидания,
        ухода, остановки и периода — итогом прошлого шага, — повод спросить, где здесь разрыв."""
        for x in self.m.links:
            if not (x.flow and x.dashed and not x.back):
                continue
            if as_dict(self.m.node.get(x.src)).get("type") == "trigger":
                continue        # у ветки триггера подпись — ответ, условие уже задал ромб; штрих — разрыв после него
            label = norm(x.label)
            answer = label in ANSWER_WORDS or label.startswith(ANSWER_START)
            if not label:
                self.add("XPM-F05", f"линия {x.src} → {x.dst}: штриховая без подписи — без подробностей не видно, что "
                                    "держит переход: подпишите, чего ждут или почему уходят, в 2–4 слова", link=x.ref)
            elif answer and not any(s in label for s in WAIT_STEMS):
                self.add("XPM-F05", f"линия {x.src} → {x.dst}: штриховая с подписью-условием «{x.label}» — штрих "
                                    "значит, что переход пока не обеспечен и участник может ждать или уйти, а не "
                                    "что ветка условная: условие ставят триггером с вопросом; если разрыв есть, "
                                    "подпишите, чего ждут или почему уходят", link=x.ref)
            elif not answer and not holds_transition(x.label):
                self.add("XPM-F05", f"линия {x.src} → {x.dst}: подпись штриховой «{x.label}» не говорит, что держит "
                                    "переход, — итог прошлого шага читается условием, и разрыва не видно: подпишите, "
                                    "чего ждут или почему уходят, а итог шага оставьте в выходе точки", link=x.ref)

    def f06(self):
        stable = self.m.passport.get("status") == "stable"
        for z in self.m.zones:
            kind = known(z.get("kind"), ZONE_KIND, "зона")
            span = f"{sid(z.get('from'))}–{sid(z.get('to'))}"
            note = txt(z.get("note")).rstrip(".")
            what = f"{kind} «{sid(z.get('id'))}» на участке {span}" + (f" («{note}»)" if note else "")
            ref = self.part_ref("zone", z)
            if stable:
                self.add("XPM-F06", f"{what} — карта закрыта (stable), а зона открыта: проясните участок и уберите "
                                    "зону или верните карту в работу (draft)", node=sid(z.get("from")),
                         severity="warning", ref=ref)
            else:
                self.add("XPM-F06", f"{what} — пока на карте есть серые зоны и белые пятна, карта не закончена: "
                                    "проясните участок на сессии и уберите зону", node=sid(z.get("from")), ref=ref)

    def f08(self):
        if not any(n.get("edge") == "начало" or (n.get("type") == "event" and n.get("role") == "старт")
                   for n in self.m.nodes):
            self.add("XPM-F08", "на карте не отмечено начало — нет ни edge: начало, ни старт-события: не видно, где "
                                "процесс входит в карту и откуда её читать — отметьте edge: начало у точки, с которой "
                                "процесс входит в карту, или поставьте перед ней старт-событие; edge: продолжение — "
                                "там, где карта обрезана и процесс идёт дальше, конец ветки без исходящих линий "
                                "отмечать не нужно")

    def f10(self):
        """Машинная половина F10: барьер, который держит переход, оставляет след и на линии. В барьере точки слова
        остановки или ожидания, а все линии тока дальше — из точки и из её триггера той же дорожки — сплошные. Остальное
        — луч."""
        m = self.m
        for n in m.points():
            nid = sid(n.get("id"))
            if nid is None:
                continue
            nxt = [x for x in m.out.get(nid, []) if x.flow and not x.back]
            for x in list(nxt):
                t = as_dict(m.node.get(x.dst))
                if t.get("type") == "trigger" and sid(t.get("lane")) == sid(n.get("lane")):
                    nxt += [y for y in m.out.get(x.dst, []) if y.flow and not y.back]
            if not nxt or any(x.dashed for x in nxt):
                continue
            hold = next((b for b in as_list(n.get("barriers")) if stops_transition(item_text(b))), None)
            if hold is not None:
                self.add("XPM-F10", f"{m.who(n)}: барьер «{short(item_text(hold), 60)}» — ход здесь может встать, а "
                                    "линии тока дальше сплошные: без подробностей блок скрыт, и места не видно — если "
                                    "барьер держит переход, сделайте линию штриховой и подпишите, что держит",
                         node=nid, field="barriers")

    def f11(self):
        for n in self.m.points():
            if n.get("optional") is True and not txt(n.get("condition")):
                self.add("XPM-F11", f"{self.m.who(n)}: опциональная точка без условия (condition) — неясно, когда она "
                                    "бывает: запишите, при каком условии точка есть", node=sid(n.get("id")),
                         field="condition")

    def f12(self):
        m = self.m
        for n in m.nodes:
            nid = sid(n.get("id"))
            if n.get("type") not in ("point", "event") or nid is None or m.out.get(nid):
                continue
            words = re.findall(r"[a-zа-я]+", norm(n.get("name")))
            if words and len(words) <= 3 and END_WORDS & set(words) and set(words) <= END_WORDS | END_FILLERS:
                self.add("XPM-F12", f"{m.who(n)}: лишний узел завершения — он ничего не меняет в процессе, а только "
                                    "отмечает конец: кончите карту последней содержательной точкой, а если карта "
                                    "здесь обрезана и процесс идёт дальше, отметьте у этой точки edge: продолжение",
                         node=nid)

    def f13(self):
        """Цикл законен, но у возврата есть условие: он выходит из ветки триггера или подписан."""
        m = self.m
        for x in m.links:
            if not (x.flow and x.back) or x.label:
                continue
            if as_dict(m.node.get(x.src)).get("type") == "trigger":
                continue        # неподписанную ветку триггера ловит F01
            self.add("XPM-F13", f"линия {x.src} → {x.dst}: возврат без условия — не видно, когда процесс идёт на "
                                "повтор и когда выходит из цикла: поставьте перед возвратом триггер с вопросом или "
                                "подпишите возврат его условием", link=x.ref)

    def f14(self):
        """Канал у передачи на стыке с актором — у линии тока и у направленного взаимодействия между точкой актора и
        точкой агента: у линии, у пункта выхода отправителя или у пункта входа получателя. Канал на стыке — то, чем
        актор пользуется; между агентами канал пишут, только если его назвали в разговоре. Синхронная встреча — не
        передача: у неё нет отправителя."""
        m = self.m

        def named(items) -> bool:
            return any(isinstance(v, dict) and sid(v.get("channel")) is not None for v in as_list(items))

        def actor(lid) -> bool:
            return as_dict(m.lane.get(lid)).get("kind") == "актор"

        for x in m.links:
            if x.implicit or x.back or (x.interaction and x.sync) or x.channel:
                continue
            a, b = as_dict(m.node.get(x.src)), as_dict(m.node.get(x.dst))
            if a.get("type") != "point" or b.get("type") != "point":
                continue
            la, lb = sid(a.get("lane")), sid(b.get("lane"))
            if la is None or lb is None or la == lb or not (actor(la) or actor(lb)):
                continue
            if named(a.get("out")) or named(b.get("in")):
                continue
            self.add("XPM-F14", f"передача {x.src} → {x.dst} из дорожки «{m.lane_name(la)}» в «{m.lane_name(lb)}» без "
                                "канала — на стыке с актором без подробностей не видно, каким путём уходит и куда "
                                "приходит: назовите канал у пунктов выхода и входа (channel) или у линии; канал "
                                "неизвестен — вопрос на сессию", link=x.ref)

    # --- связи с другими слоями и методами

    def address_problem(self, key: str, code: str, vid: str, rest: str | None) -> str | None:
        """Почему адрес не годится для связи карты; годится — None. Адрес уже в форме канона (ADDRESS)."""
        addr = f"{key}:{rest}" if rest else key
        if key in LINKS and not rest:
            want = f"hm:{vid}:<карта>/{HM_PREFIX[vid]}-<номер>" if code == "hm" else f"{key}:<slug>"
            return f"в адресе {addr} нет id записи — у этой связи адрес записи: {want}"
        if key in LINKS:
            if code == "hm":
                mt, pref = HM_ID.match(rest), HM_PREFIX[vid]
                if not mt or mt.group(2) != pref:
                    return (f"в адресе {addr} id «{rest}» не по форме — у элемента Карты гипотез id — папка карты и "
                            f"номер автора: hm:{vid}:<карта>/{pref}-<номер>, буква — кириллица")
                return None
            if not SLUG.match(rest):
                return (f"в адресе {addr} «{rest}» — не slug записи: латиница, цифры и дефисы, как у строки "
                        f"docs/{code}/{vid}.md")
            return None
        if code in ("project", "sim"):
            return (f"связь вниз — {addr}: продукт и Карта реализации историй ссылаются на карту сами "
                    f"(xpm:point:{self.slug}/<id>), а карта видит их в аудите и приложении — уберите связь и передайте "
                    "её получателю строкой «что передать»")
        if code == "xpm":
            return (f"связь {addr} с картой процесса — карты связаны полями pair паспорта и map точки, а не refs: "
                    "уберите связь или перенесите её в pair или map")
        if code == "swot":
            return (f"связь {addr} со SWOT — карта опирается на ставки через Карту гипотез: свяжите карту с целью или "
                    "гипотезой (hm:goal, hm:hypothesis), а ставку держит гипотеза")
        if code in ("business", "ajtbd", "hm"):
            return (f"на {key} карта не ссылается — её связи: {', '.join(LINKS)} (docs/xpm/README.md § Связи): "
                    "измените вид или уберите связь")
        return (f"«{code}» в адресе {addr} — не код метода и не слой стратегии: карта ссылается на business, ajtbd и "
                "hm — <слой>:<вид>:<slug> или hm:<вид>:<карта>/<номер>")

    def l01_l02(self):
        """Форма связи (L01) и её место и род по таблице связей слоя (L02). Адрес не в форме канона и пропущенные ref и
        rel ловит схема, связь без пояснения — L05."""
        m = self.m
        for kind, obj, places, nid, refs in m.ref_holders():
            who = m.holder_word(kind, obj, nid)
            at, field = self.holder_ref(kind, obj, nid)
            seen = set()
            for r in refs:
                if not isinstance(r, dict) or not isinstance(r.get("ref"), str):
                    continue
                addr, rel = r["ref"], r.get("rel") if isinstance(r.get("rel"), str) else None
                mt = ADDRESS.match(addr)
                if not mt:
                    continue
                code, vid, rest = mt.groups()
                key = f"{code}:{vid}"
                inst = LINKS[key][0] if key in LINKS else ""
                what = f"связь {inst + ' ' if inst else ''}{addr}"
                if (addr, rel) in seen:
                    self.add("XPM-L01", f"{who}: {what} родом «{rel or '?'}» повторяется — у сущности одна такая "
                                        "связь: пояснения соберите в одной, лишнюю уберите", node=nid, ref=at,
                             field=field)
                    continue
                seen.add((addr, rel))
                problem = self.address_problem(key, code, vid, rest)
                if problem:
                    self.add("XPM-L01", f"{who}: {problem}", node=nid, ref=at, field=field)
                    continue
                _, allowed, rels = LINKS[key]
                if not places & set(allowed):
                    own = next((p for p in allowed if PLACE_OF.get(p) == kind), None)   # дорожка не актора и т. п.
                    fix = PLACE_FIX[own] if own else \
                        f"не на своём месте: её держит {' или '.join(PLACE[p] for p in allowed)} — перенесите связь туда"
                    self.add("XPM-L02", f"{who}: {what} — {fix}", node=nid, ref=at, field=field)
                if isinstance(rel, str) and rel in REL and rel not in rels:
                    want = " или ".join(f"«{x}»" for x in rels)
                    self.add("XPM-L02", f"{who}: {what} родом «{rel}» — у этой связи род {want} (таблица связей — "
                                        "docs/xpm/README.md § Связи): измените rel; другой род — словом владельца "
                                        "шаблона", node=nid, ref=at, field=field)

    def l03(self):
        stable = self.m.passport.get("status") == "stable"
        for kind, obj, _, nid, refs in self.m.ref_holders():
            who = self.m.holder_word(kind, obj, nid)
            at, field = self.holder_ref(kind, obj, nid)
            for r in refs:
                c = as_dict(as_dict(r).get("claim"))
                if c.get("state") != "допущение":
                    continue
                by = txt(c.get("by"))
                what = f"{who}: пояснение связи {txt(as_dict(r).get('ref')) or '?'} — допущение" + \
                       (f": предложил {by}" if by else "")
                if stable:
                    self.add("XPM-L03", f"{what} — карта закрыта (stable), а пояснение не подтверждено: подтвердите его "
                                        "у владельца (claim.state: подтверждено, кем и когда) или верните карту в работу "
                                        "(draft)", node=nid, severity="warning", ref=at, field=field)
                else:
                    self.add("XPM-L03", f"{what} — владелец его не подтвердил: покажите пояснение владельцу; подтвердит "
                                        "— claim.state: подтверждено, кем и когда, отклонит — измените пояснение или "
                                        "уберите связь", node=nid, ref=at, field=field)

    def l05(self):
        """Пояснение связи: на живой сессии связь ставят сразу, а пояснение дописывают после
        (.claude/rules/method-layers.md §2) — у карты draft это предупреждение, у stable пояснение обязательно."""
        stable = self.m.passport.get("status") == "stable"
        for kind, obj, _, nid, refs in self.m.ref_holders():
            who = self.m.holder_word(kind, obj, nid)
            at, field = self.holder_ref(kind, obj, nid)
            for r in refs:
                if not isinstance(r, dict):
                    continue
                why = r.get("why")
                if why is not None and not (isinstance(why, str) and not why.strip()):
                    continue                    # пояснение есть; не строка — находка схемы
                addr = txt(r.get("ref")) or "?"
                mt = ADDRESS.match(addr)
                key = f"{mt.group(1)}:{mt.group(2)}" if mt else ""
                what = f"связь {LINKS[key][0] + ' ' if key in LINKS else ''}{addr}"
                if stable:
                    self.add("XPM-L05", f"{who}: {what} без пояснения (why) — карта закрыта (stable), а почему "
                                        "связаны, не написано: допишите пояснение или верните карту в работу (draft)",
                             node=nid, severity="error", ref=at, field=field)
                else:
                    self.add("XPM-L05", f"{who}: {what} без пояснения (why) — связь поставлена, а почему связаны, не "
                                        "написано: допишите, что что дополняет и откуда идёт; у закрытой карты "
                                        "(stable) пояснение обязательно", node=nid, ref=at, field=field)

    def f09(self):
        md = self.path.parent / "map.md"
        if not md.is_file():
            self.add("XPM-F09", f"рядом нет map.md — читаемый вид карты не собран: xpm.py build {self.arg}")
            return
        try:
            first = md.read_text(encoding="utf-8").split("\n", 1)[0]
        except (OSError, UnicodeDecodeError):
            first = ""
        mt = MD_HASH.search(first)
        if not mt:
            self.add("XPM-F09", f"в map.md нет отметки сборки — файл правили руками или собирали не xpm.py: "
                                f"пересоберите — xpm.py build {self.arg}")
        elif mt.group(1) != source_hash(self.data):
            self.add("XPM-F09", f"map.md собран из другой версии map.yaml — пересоберите: xpm.py build {self.arg}")

    # --- вид карты (map.view.yaml)

    VIEW_REF = re.compile(r"^xpm:(?:(point|trigger|event):([a-z0-9]+(?:-[a-z0-9]+)*)/(.+)"
                          r"|link:([a-z0-9]+(?:-[a-z0-9]+)*)/([^>]+)>(.+))$")
    TRIGGER_OUT = ("право", "верх", "низ")     # ветки триггера — по вершинам ромба (notation.md § Узлы)

    def v01(self):
        """Закрепления вида — по карте: узел того вида, что в адресе, или линия из links либо ветка строки таблицы
        триггера; ряд — из рядов дорожки узла, у узла без своего row; точки излома — на дорожках и рядах карты;
        стороны — по виду линии: линия тока выходит из точки и события справа, из триггера — по вершинам, входит
        слева, взаимодействие примыкает сверху и снизу; подпись — у линии с подписью или каналом; на элемент одно
        закрепление. Закрепление, у которого адрес не по форме, назвала VIEW-SCHEMA — здесь оно пропускается."""
        if not isinstance(self.view, dict):
            return
        m, name, first = self.m, self.view_path().name, {}
        lines = {}
        for x in m.links:
            lines.setdefault((x.src, x.dst), []).append(x)
        for k, pin in enumerate(as_list(self.view.get("pins")), 1):
            ref = as_dict(pin).get("ref")
            hit = self.VIEW_REF.match(ref) if isinstance(ref, str) else None
            if not hit:
                continue
            st = as_dict(as_dict(pin).get("set"))

            def add(message, node=None, link=None):
                self.add("XPM-V01", f"закрепление {k} ({ref}): {message}", node=node, link=link, file=name)

            kind, slug, nid, lslug, a, b = hit.groups()
            if (slug or lslug) != self.slug:
                add(f"ведёт на карту «{slug or lslug}», а вид — карты «{self.slug}»: в адресе — карта этого вида")
                continue
            if ref in first:
                add(f"у элемента уже есть закрепление {first[ref]} — сведите set обоих в одно")
                continue
            first[ref] = k
            if kind:
                n = m.node.get(nid)
                if n is None:
                    add(f"узла {nid} на карте нет — снимите закрепление: узел удалён или его номер другой")
                    continue
                t = n.get("type")
                if t != kind:
                    fix = (f"адрес узла — xpm:{t}:{self.slug}/{nid}" if t in TYPE_WORD
                           else "вид узла неизвестен — поправьте его type в карте")
                    add(f"{m.who(nid)} — не {TYPE_WORD[kind]}: в адресе — вид узла по его type; {fix}", node=nid)
                    continue
                row = sid(st.get("row"))
                if row is not None:
                    lane, own = sid(n.get("lane")), sid(n.get("row"))
                    rows = m.rows_of(lane)
                    if row not in rows:
                        add(f"ряда «{row}» нет в дорожке «{m.lane_name(lane)}» — ряды дорожки: "
                            f"{', '.join(rows) if rows else 'нет, она — один ряд'}", node=nid)
                    elif own is not None and own != row:
                        add(f"у {m.who(nid, 'gen')} ряд записан в карте — «{own}»: ряд — часть карты, вид его не "
                            "меняет; уберите row из закрепления или поправьте карту", node=nid)
                continue
            got = lines.get((a, b))
            at = f"{a}→{b}"
            if not got:
                add(f"линии {a} → {b} на карте нет — снимите закрепление: линию удалили или в адресе не та сторона, "
                    "адрес — от from к to", node=a if a in m.node else None)
                continue
            for i, pt in enumerate(as_list(st.get("via")), 1):
                lane, row = sid(as_dict(pt).get("lane")), sid(as_dict(pt).get("row"))
                if lane is not None and lane not in m.lane:
                    add(f"точка излома {i}: дорожки «{lane}» на карте нет", link=at)
                elif lane is not None and row is not None and row not in m.rows_of(lane):
                    add(f"точка излома {i}: ряда «{row}» нет в дорожке «{m.lane_name(lane)}»", link=at)
            x = got[0]
            for key, end in (("out", a), ("in", b)):
                side = st.get(key)
                if not isinstance(side, str):
                    continue
                if x.interaction:
                    ok, rule = ("верх", "низ"), "взаимодействие примыкает к знаку сверху и снизу"
                elif key == "in":
                    ok, rule = ("лево",), "линия тока входит в знак слева"
                elif as_dict(m.node.get(end)).get("type") == "trigger":
                    ok, rule = self.TRIGGER_OUT, "ветки выходят из правой, верхней и нижней вершин ромба"
                else:
                    ok, rule = ("право",), "линия тока выходит из знака справа"
                if side not in ok:
                    add(f"{key}: «{side}» у {m.who(end, 'gen')} — {rule} (references/notation.md § Линии): "
                        f"поставьте {' или '.join(f'«{w}»' for w in ok)} или уберите {key}", link=at)
            if "label" in st and not any(y.label or y.channel for y in got):
                add("у линии нет ни подписи, ни канала — закреплять нечего: уберите label из set", link=at)


def _stem(w: str) -> str:
    k = 0
    while len(w) > 4 and k < 2 and w[-1] in "аяоеиыьйую":
        w, k = w[:-1], k + 1
    return w


def _words(s) -> list[str]:
    return re.findall(r"[0-9a-zа-я]+", norm(s))


def holds_transition(label) -> bool:
    """F05: подпись штриховой говорит, что держит переход, — ожидание, уход, остановка или период."""
    words = _words(label)
    return any(w in HOLD_WORDS or w.startswith(HOLD_STARTS) for w in words) or any(s in norm(label) for s in WAIT_STEMS)


def stops_transition(text) -> bool:
    """F10: в барьере слова остановки или ожидания — началом слова или после «не»."""
    words = _words(text)
    return any(w.startswith(STOP_STARTS) for w in words) or \
        any(a == "не" and b.startswith(STOP_AFTER_NOT) for a, b in zip(words, words[1:]))


def check_map(path: Path, repo: Path) -> list[Finding]:
    return check_map_full(path, repo)[0]


def check_map_full(path: Path, repo: Path) -> tuple[list[Finding], int]:
    """Находки карты и файлов общего контекста рядом с ней и число предупреждений и подсказок, которые человек решил в
    файле находок."""
    c = Checker(path, repo)
    return c.with_context(c.run())


def print_findings(path: Path, repo: Path, items: list[Finding], name: str = "", hidden: int = 0):
    print(f"{name or path.parent.name} — {show(path, repo)}")
    if not items:
        print("  находок нет")
    for f in items:
        where = f"{f.file} · " if f.file != path.name else ""
        print(f"  {SEV_WORD[f.severity]:<14}  {where}{f.message} ({f.code})")
    c = Counter(f.severity for f in items)
    print(f"  итог: ошибок {c['error']} · предупреждений {c['warning']} · к сведению {c['info']}")
    if hidden:
        print(f"  решены человеком в файле находок и не показаны: {hidden}")


def map_name(path: Path) -> str:
    return txt(as_dict(as_dict(load_yaml(path)[0]).get("map")).get("name"))


def cmd_check(maps: list[Path], repo: Path, as_json: bool) -> int:
    if not maps:
        msg = f"карт нет: в {show(repo / DOCS_XPM, repo)}/ нет */map.yaml"
        if as_json:
            print("[]")
            print(msg, file=sys.stderr)
        else:
            print(msg)
        return EXIT_OK
    found = []
    for p in maps:
        items, hidden = check_map_full(p, repo)
        found += items
        if not as_json:
            name = map_name(p)
            print_findings(p, repo, items, f"Карта «{name}» ({p.parent.name})" if name else "", hidden)
    if as_json:
        print(json.dumps([asdict(f) for f in found], ensure_ascii=False, indent=1))
    elif len(maps) > 1:
        c = Counter(f.severity for f in found)
        print(f"всего карт {len(maps)}: ошибок {c['error']} · предупреждений {c['warning']} · "
              f"к сведению {c['info']}")
    return EXIT_FINDINGS if any(f.severity == "error" for f in found) else EXIT_OK


# ------------------------------------------------------------------ index и rules

def index_key(folder: Path, repo: Path) -> str:
    """Ключ папки карты в индексе по папкам — как его сверяет общая проверка: путь от корня репозитория (repo), точно и
    целиком, а у папки вне корня — абсолютный путь. Имя папки ключом не годится: оно подошло бы и чужой папке."""
    f = Path(folder).resolve()
    try:
        return f.relative_to(Path(repo).resolve()).as_posix()
    except ValueError:
        return str(f)


def indexes(maps: list[Path], repo: Path, checkers: dict | None = None) -> dict:
    """Индексы карт по папкам: {<путь папки от корня репозитория>: {<файл карты>: индекс}}; индекс одной карты в этой
    форме берёт общая проверка (context.py check --index, context.py merge --index) и сверяет ключ с папкой файла слоя.
    Карта не читается или не проходит схему (Checker.broken) — индекс её папки пуст."""
    checkers = checkers or {}
    out = {}
    for p in maps:
        c = checkers.get(p) or Checker(p, repo)
        out[index_key(p.parent, repo)] = {} if c.broken() else {p.name: c.index()}
    return out


def cmd_index(maps: list[Path], repo: Path, as_json: bool) -> int:
    """Индексы карт. Карта не читается или не проходит схему — её индекс пуст, причина в stderr, код 1: по неполному
    индексу общая проверка и слияние находок потеряли бы записи; такую карту аудит не сливает."""
    checkers = {p: Checker(p, repo) for p in maps}
    rc = EXIT_OK
    for c in checkers.values():
        why = c.broken()
        if why:
            rc = EXIT_FINDINGS
            print(f"Карта {c.arg}: адресов нет, потому что map.yaml {why}. По неполному индексу общая проверка и "
                  f"слияние находок потеряли бы записи: исправьте файл (xpm.py check {c.arg})", file=sys.stderr)
    out = indexes(maps, repo, checkers)
    if as_json:
        print(json.dumps(out, ensure_ascii=False, indent=1))
        return rc
    if not maps:
        print(f"карт нет: в {show(repo / DOCS_XPM, repo)}/ нет */map.yaml")
    for p, (label, files) in zip(maps, out.items()):
        if not files:
            continue                                      # почему — уже в stderr
        idx = files[p.name]
        name = map_name(p)
        print(f"Адреса карты «{name or label}» ({label}) — {idx['map']} ({STATUS[idx['status']]}): записи общего "
              f"контекста этих элементов — в {p.name.removesuffix('.yaml')}.{{comments,changes,marks,findings}}.yaml")
        for ref, e in idx["elements"].items():
            tail = f" · {STATUS[e['status']]}" if "status" in e else ""
            print(f"  {ref} — {ELEMENT_WORD.get(e['kind'], e['kind'])}{tail}")
        if idx["links"]:
            print(f"  ссылается на: {', '.join(idx['links'])}")
    return rc


NO_DECISION = "решением не закрывают"


def cmd_rules(as_json: bool) -> int:
    if as_json:
        print(json.dumps([{"code": k, "severity": r.severity, "stable_severity": STABLE_SEVERITY.get(k), "act": r.act,
                           "rule": r.checks} for k, r in ALL_RULES.items()], ensure_ascii=False, indent=1))
        return EXIT_OK
    print("| код | тяжесть | что проверяет |")
    print("|---|---|---|")
    for k, r in ALL_RULES.items():
        st = STABLE_SEVERITY.get(k)
        print(f"| {k} | {r.severity}{' → ' + st + ' у карты stable' if st else ''}"
              f"{' · ' + NO_DECISION if r.act else ''} | {r.checks} |")
    return EXIT_OK


# ------------------------------------------------------------------ build

def md_cell(s) -> str:
    return txt(s).replace("|", "\\|") or "—"


def md_list(xs) -> str:
    return "; ".join(md_cell(x) for x in xs) if xs else "—"


def link_words(m: Model, x: Link, incoming: bool = False) -> str:
    """Линия словами: «→ 2», «⇢ 3 (не обеспечен)», «⋮ 7 (взаимодействие синхронное, канал: Телефон)»."""
    other = x.src if incoming else x.dst
    attrs = []
    if x.interaction:
        sign = "⋮"
        attrs.append("взаимодействие " + ("синхронное" if x.sync else "направленное"))
    elif x.back:
        sign = "↶"
        attrs.append("возврат")
        if x.dashed:
            attrs.append("не обеспечен")
    elif x.dashed:
        sign = "⇠" if incoming else "⇢"
        attrs.append("не обеспечен")
    else:
        sign = "←" if incoming else "→"
    if x.channel:
        attrs.append(f"канал: {m.channel_name(x.channel)}")
    if x.delay is not None:
        d = " — ".join(t for t in (txt(x.delay.get("time")), txt(x.delay.get("reason"))) if t)
        attrs.append(f"задержка: {d}" if d else "задержка")
    s = f"{sign} {other}"
    if x.label:
        s += f" «{x.label}»"
    if attrs:
        s += f" ({', '.join(attrs)})"
    return s


def sign_line(m: Model, n: dict) -> str:
    t = n.get("type")
    if t == "point":
        out_ = n.get("control") == "вне контроля"
        head = ("○ точка вне контроля" if out_ else "● ключевая точка")
        mods = []
        if n.get("optional") is True:
            mods.append("опциональная")
        joint = item_texts(n.get("joint"), "name")
        if joint:
            mods.append("совместная (" + ", ".join(f"+ {j}" for j in joint) + ")")
        if n.get("wip") is True:
            mods.append("в разработке")
        if mods:
            head += ", " + ", ".join(mods)
    elif t == "trigger":
        head = "◇ триггер" + (", с таблицей решений" if as_list(as_dict(n.get("table")).get("rows")) else "")
    elif t == "event":
        role = known(n.get("role"), ROLE)
        head = "◇ событие" + (f" — {role}" if role else "")
    else:
        head = "узел"
    parts = [head]
    lane_id = sid(n.get("lane"))
    parts.append(m.lane_name(lane_id) if lane_id in m.lane else f"дорожка «{lane_id}» (нет на карте)")
    row_id = sid(n.get("row"))
    if row_id:
        rname = txt(m.row(lane_id, row_id).get("name"))
        parts.append(f"ряд «{rname}»" if rname else f"ряд `{row_id}`")
    if n.get("edge") == "начало":
        parts.append("граница: процесс входит в карту")
    elif n.get("edge") == "продолжение":
        parts.append("граница: карта обрезана, процесс идёт дальше")
    if known(n.get("basis"), NODE_BASIS):
        parts.append(f"основание: {n['basis']}")
    return " · ".join(parts)


def item_words(m: Model, a) -> str:
    """Пункт входа или выхода: «паспорт — вещь, канал «Регистратура»»."""
    if not isinstance(a, dict):
        return txt(a)
    attrs = []
    if known(a.get("nature"), NATURE):
        attrs.append(a["nature"])
    if sid(a.get("channel")):
        attrs.append(f"канал «{m.channel_name(sid(a.get('channel')))}»")
    return txt(a.get("text")) + (f" — {', '.join(attrs)}" if attrs else "")


def means_words(m: Model, a: dict) -> str:
    """Средство точки: «расписание в МИС — есть, канал «Телефон»»."""
    a = as_dict(a)
    attrs = [known(a.get("status"), MEANS_STATUS, "пометки нет")]
    if sid(a.get("channel")):
        attrs.append(f"канал «{m.channel_name(sid(a.get('channel')))}»")
    return txt(a.get("text")) + f" — {', '.join(attrs)}"


def remedies_words(b: dict) -> str:
    rem = [f"{item_text(r)} ({remedy_status(r)})" for r in as_list(b.get("remedies")) if item_text(r)]
    return "; ".join(rem)


def barrier_words(b: dict) -> str:
    s = txt(b.get("text")) + " → " + (remedies_words(b) or "средств пока нет")
    if known(b.get("basis"), BARRIER_BASIS):
        s += f" (основа: {b['basis']})"
    return s


def claim_words(c) -> str:
    """Статус пояснения словами: «допущение — агент, ГГГГ-ММ-ДД», «подтверждено — Владелец, ГГГГ-ММ-ДД; предложение
    агента»; без статуса — пустая строка: пояснение дал владелец или участник."""
    c = as_dict(c)
    st = c.get("state")
    if st not in ("допущение", "подтверждено"):
        return ""
    by, at = txt(c.get("by")), txt(c.get("at"))
    s = st + (" — " + ", ".join(x for x in (by, at) if x) if by or at else "")
    origin = CLAIM_ORIGIN.get(c.get("origin"))
    if origin and not (c.get("origin") == "агент" and norm(by) == "агент"):
        s += f"; {origin}"
    return s


def ref_words(r) -> str:
    """Связь словами: «раскрывает `ajtbd:job:…`: пояснение _(допущение — агент, ГГГГ-ММ-ДД)_»."""
    r = as_dict(r)
    s = f"{txt(r.get('rel')) or '?'} `{txt(r.get('ref')) or '?'}`"
    s += f": {txt(r.get('why'))}" if txt(r.get("why")) else " — пояснения пока нет"
    cw = claim_words(r.get("claim"))
    return s + (f" _({cw})_" if cw else "")


def refs_brief(refs) -> list[str]:
    """Связи коротко, для таблиц дорожек и каналов: «соответствует `business:stakeholder:…`», у допущения — пометка."""
    out = []
    for r in as_list(refs):
        r = as_dict(r)
        if txt(r.get("ref")):
            mark = " (допущение)" if as_dict(r.get("claim")).get("state") == "допущение" else ""
            out.append(f"{txt(r.get('rel')) or '?'} `{txt(r.get('ref'))}`{mark}")
    return out


def node_md(m: Model, n: dict, level: str) -> list[str]:
    nid = sid(n.get("id")) or "?"
    out = [f"{level} {nid}. {txt(n.get('name')) or '(без имени)'}", "", sign_line(m, n)]
    if txt(n.get("note")):
        out += ["", f"_{txt(n.get('note'))}_"]
    items = []

    def item(label, values):
        vals = [v for v in values if v]
        if not vals:
            return
        if len(vals) == 1:
            items.append(f"- **{label}:** {vals[0]}")
        else:
            items.append(f"- **{label}:**")
            items.extend(f"  - {v}" for v in vals)

    outs = [link_words(m, x) for x in m.out.get(nid, [])]
    ins = [link_words(m, x, incoming=True) for x in m.inc.get(nid, [])]
    if outs:
        items.append("- **Линии:** " + " · ".join(outs))
    if ins:
        items.append("- **Входят:** " + " · ".join(ins))
    if n.get("optional") is True or txt(n.get("condition")):
        item("Когда бывает", [txt(n.get("condition")) or "условие не записано"])
    if n.get("control") == "вне контроля":
        item("Почему вне контроля", [txt(n.get("control_reason")) or "причина не записана"])
    item("Каналы", [", ".join(m.channel_name(sid(c)) for c in as_list(n.get("channels")))])
    ins_ = [item_words(m, a) for a in as_list(n.get("in")) if item_text(a)]
    if not ins_ and n.get("type") == "point":
        feed = m.feeders(nid)
        if feed:
            ins_ = [("выход " + ("точки " if len(feed) == 1 else "точек ") +
                     ", ".join(f"{f} «{m.name(f)}»" for f in feed))]
    item("Вход", ins_)
    item("Действия", texts(n.get("actions")))
    item("Барьеры", [barrier_words(as_dict(b)) for b in as_list(n.get("barriers"))])
    item("Средства", [means_words(m, a) for a in as_list(n.get("means")) if item_text(a)])
    item("Выход", [item_words(m, a) for a in as_list(n.get("out")) if item_text(a)])
    item("Идеи", texts(n.get("ideas")))
    item("Инсайты", texts(n.get("insights")))
    item("Мысли", texts(n.get("thoughts")))
    item("Чувства", texts(n.get("feelings")))
    for title, vals in as_dict(n.get("sections")).items():
        item(txt(str(title)), texts(vals))
    if n.get("type") == "event":
        att = sid(n.get("attach"))
        if att:
            item("Пристыкована", [f"к {m.who(att, 'dat')}"])
        item("Источник сигнала", [txt(n.get("source"))])
        item("Код статуса", [txt(n.get("code"))])
    if isinstance(n.get("map"), str) and n.get("map"):
        item("Вложенная карта", [f"`{n['map']}`"])
    links_ = [ref_words(r) for r in as_list(n.get("refs")) if isinstance(r, dict)]
    links_ += [f"участник «{item_text(p, 'name')}» — {ref_words(r)}" for p in as_list(n.get("joint"))
               if isinstance(p, dict) for r in as_list(p.get("refs")) if isinstance(r, dict)]
    item("Связи", links_)
    if items:
        out += [""] + items
    table = as_dict(n.get("table"))
    rows = [as_dict(r) for r in as_list(table.get("rows"))]
    if rows:                                         # у триггера строка — ветка (to), у точки — вердикт
        point = n.get("type") == "point"
        cols = texts(table.get("columns"))
        width = max([len(cols)] + [len(as_list(r.get("cells"))) for r in rows])
        cols = cols + [""] * (width - len(cols))
        last = "вердикт" if point else "ветка"
        out += ["", "Таблица решений" + (" внутри точки:" if point else ":"), "",
                "| " + " | ".join(md_cell(c) for c in cols) + f" | {last} |", "|" + "---|" * (width + 1)]
        for r in rows:
            cells = [txt(c) for c in as_list(r.get("cells"))]
            cells += [""] * (width - len(cells))
            if point:
                end = md_cell(r.get("verdict")) if txt(r.get("verdict")) else "вердикт не записан"
            else:
                end = f"→ {md_cell(sid(r.get('to')))}" if sid(r.get("to")) else "ветка не указана"
                if txt(r.get("label")):
                    end += f" «{md_cell(r.get('label'))}»"
            out.append("| " + " | ".join(md_cell(c) for c in cells) + f" | {end} |")
    return out + [""]


def stage_groups(m: Model):
    """Узлы по этапам: этап длится от своего первого узла до первого узла следующего (порядок — порядок узлов)."""
    starts = []
    for s in m.stages:
        fr = sid(s.get("from"))
        if fr in m.pos:
            starts.append((m.pos[fr], s))
    starts.sort(key=lambda t: t[0])
    groups = []
    if not starts:
        return [(None, m.nodes)]
    if starts[0][0] > 0:
        groups.append(({"name": "До первого этапа"}, m.nodes[: starts[0][0]]))
    for k, (pos, s) in enumerate(starts):
        end = starts[k + 1][0] if k + 1 < len(starts) else len(m.nodes)
        groups.append((s, m.nodes[pos:end]))
    return groups


LEGEND_SIGNS = (
    ("●", "ключевая точка: место встречи, решения или преобразования"),
    ("○", "точка вне контроля: не можем или не намерены влиять на ближайшем шаге"),
    ("● опциональная", "точка, которая то есть, то нет: над ней — дуга обхода"),
    ("● совместная", "точка, где ситуативно участвует тот, у кого нет своей дорожки"),
    ("◇ триггер", "развилка: вопрос в имени, ответы — на ветках или в таблице решений"),
    ("◇ событие", "мгновенное изменение: старт цепочки, веха, управляющее, зарубка, внешний сигнал"),
    ("→", "линия тока: переход обеспечен"),
    ("⇢", "линия тока с разрывом: переход пока не обеспечен — может прерваться или затянуться"),
    ("↶", "возврат к более ранней точке"),
    ("⋮", "линия взаимодействия между ключевыми точками разных дорожек: синхронное или направленное"),
    ("граница", "процесс входит в карту (edge: начало, стрелка слева) или карта обрезана, а процесс идёт дальше "
                "(edge: продолжение, стрелка справа); точка без исходящих линий — обычный конец ветки"),
)


def render_md(m: Model, slug: str, h: str) -> str:
    p = m.passport
    L = ["<!-- Производный файл: собирает xpm.py build из map.yaml — правится map.yaml, не этот файл. "
         f"Хэш map.yaml: sha256:{h} -->", ""]
    name = txt(p.get("name")) or slug
    L.append(f"# {name}")
    L.append("")
    head = ["Карта процесса-опыта"]
    if known(p.get("modality"), MODALITY):
        head.append(p["modality"])
    if p.get("status") in STATUS:
        head.append(f"{STATUS[p['status']]} (`{p['status']}`)")
    L.append(" · ".join(head))
    kinds = Counter(n.get("type") for n in m.nodes)
    nb = sum(len(as_list(n.get("barriers"))) for n in m.nodes)
    L += ["", f"Узлов {len(m.nodes)}: точек {kinds['point']}, триггеров {kinds['trigger']}, событий {kinds['event']}"
              f" · линий {sum(1 for x in m.links if not x.implicit)} · барьеров {nb}", ""]

    # паспорт
    b = as_dict(p.get("boundary"))
    rows = [("Процесс", txt(p.get("name"))), ("Целевая система", txt(p.get("system"))),
            ("Цель картирования", txt(p.get("purpose"))), ("Мыслительная позиция", txt(p.get("position"))),
            ("Модальность", known(p.get("modality"), MODALITY)),
            ("Перспектива", known(p.get("perspective"), PERSPECTIVE) or None),
            ("Граница — начало", txt(b.get("start"))), ("Граница — конец", txt(b.get("end"))),
            ("Парная карта", f"`{p['pair']}`" if isinstance(p.get("pair"), str) and p.get("pair") else None),
            ("Статус", f"{STATUS[p['status']]} (`{p['status']}`)" if p.get("status") in STATUS else ""),
            ("Авторы", ", ".join(texts(p.get("authors"))))]
    L += ["## Паспорт", "", "| поле | значение |", "|---|---|"]
    # пустое поле паспорта, которого ждёт проверка (XPM-S01), — «не заполнено»; необязательное — прочерк
    L += [f"| {k} | {md_cell(v) if v else ('—' if v is None else '— не заполнено')} |" for k, v in rows]
    if txt(p.get("context")):
        L += ["", f"**Контекст.** {txt(p.get('context'))}"]
    L.append("")

    # легенда
    L += ["## Легенда", "", "| знак | что значит |", "|---|---|"]
    L += [f"| {s} | {w} |" for s, w in LEGEND_SIGNS]
    own = [(txt(x.get("sign")), txt(x.get("meaning"))) for x in m.legend if txt(x.get("sign"))]
    if own:
        L += ["", "Свои знаки карты:", "", "| знак | что значит |", "|---|---|"]
        L += [f"| {md_cell(s)} | {md_cell(w)} |" for s, w in own]
    L.append("")

    # дорожки и каналы
    L += ["## Дорожки", "", "Сверху вниз: наверху актор, каждая следующая дорожка обслуживает ту, что выше.", "",
          "| дорожка | кто | ряды | связи | заметка |", "|---|---|---|---|---|"]
    for lane in m.lanes:
        who = [known(lane.get("kind"), LANE_KIND, "?"), known(lane.get("form") or "человек", FORM, "?")]
        if lane.get("external") is True:
            who.append("внешний")
        rows_ = []
        for r in as_list(lane.get("rows")):
            r = as_dict(r)
            label = txt(r.get("name")) or "без подписи"
            extra = [f"`{sid(r.get('id'))}`"]
            if sid(r.get("channel")):
                extra.append(f"канал «{m.channel_name(sid(r.get('channel')))}»")
            rows_.append(f"{label} ({', '.join(extra)})")
        L.append(f"| {md_cell(m.lane_name(lane))} (`{sid(lane.get('id'))}`) | {', '.join(who)} | "
                 f"{md_list(rows_)} | {md_list(refs_brief(lane.get('refs')))} | {md_cell(lane.get('note'))} |")
    L.append("")
    if m.channels:
        L += ["## Каналы", "", "| канал | связи | заметка |", "|---|---|---|"]
        for c in m.channels:
            L.append(f"| {md_cell(c.get('name'))} (`{sid(c.get('id'))}`) | {md_list(refs_brief(c.get('refs')))} | "
                     f"{md_cell(c.get('note'))} |")
        L.append("")

    # этапы и ход
    groups = stage_groups(m)
    if groups and groups[0][0] is not None:
        L += ["## Этапы", ""]
        k = 0
        for s, nodes in groups:
            if "id" not in s:
                continue
            k += 1
            fr = sid(s.get("from"))
            ids = ", ".join(sid(n.get("id")) or "?" for n in nodes)
            L.append(f"{k}. **{txt(s.get('name'))}** — с {m.who(fr, 'gen')}; узлы: {ids}")
        L.append("")
    L += ["## Ход процесса", "", "Узлы — в порядке хода; под каждым — его линии и блок под знаком.", ""]
    k = 0
    for s, nodes in groups:
        level = "####"
        if s is None:
            level = "###"
        else:
            if "id" in s:
                k += 1
                L += [f"### Этап {k}. {txt(s.get('name'))}", ""]
            else:
                L += [f"### {s['name']}", ""]
        for n in nodes:
            L += node_md(m, n, level)

    # барьеры, зоны, коридоры, связи
    L += ["## Барьеры и средства", ""]
    brs = [(n, as_dict(b)) for n in m.nodes for b in as_list(n.get("barriers"))]
    if brs:
        L += ["| узел | барьер | средства | основа |", "|---|---|---|---|"]
        for n, b in brs:
            L.append(f"| {md_cell(m.who(n))} | {md_cell(b.get('text'))} | "
                     f"{md_cell(remedies_words(b)) if remedies_words(b) else 'средств пока нет'} | "
                     f"{known(b.get('basis'), BARRIER_BASIS, '—')} |")
    else:
        L.append("Барьеров на карте нет.")
    L += ["", "## Зоны", ""]
    if m.zones:
        L += ["Серые зоны и белые пятна: пока они есть, карта не закончена.", "",
              "| зона | вид | участок | дорожки | что неясно |", "|---|---|---|---|---|"]
        for z in m.zones:
            span = f"от {m.who(sid(z.get('from')), 'gen')} до {m.who(sid(z.get('to')), 'gen')}"
            lanes_ = [m.lane_name(sid(x)) for x in as_list(z.get("lanes"))]
            L.append(f"| `{sid(z.get('id'))}` | {known(z.get('kind'), ZONE_KIND, '?')} | {md_cell(span)} | "
                     f"{md_list(lanes_) if lanes_ else 'все'} | {md_cell(z.get('note'))} |")
    else:
        L.append("Серых зон и белых пятен нет.")
    if m.corridors:
        L += ["", "## Коридоры", "", "Участок между двумя событиями, где третье событие возможно в любой момент.", "",
              "| коридор | от события | до события | событие внутри | заметка |", "|---|---|---|---|---|"]
        for c in m.corridors:
            to = sid(c.get("to"))
            L.append(f"| `{sid(c.get('id'))}` | {md_cell(m.who(sid(c.get('from'))))} | "
                     f"{md_cell(m.who(to)) if to else 'открыт'} | {md_cell(m.who(sid(c.get('event'))))} | "
                     f"{md_cell(c.get('note'))} |")
    L += ["", "## Связи с другими слоями и методами", ""]
    links_ = [(m.holder_word(kind, obj, nid, md=True), as_dict(r)) for kind, obj, _, nid, refs in m.ref_holders()
              for r in refs if isinstance(r, dict)]
    if links_:
        L += ["Карта держит связи вверх: связь живёт у сущности ниже по потоку, а тех, кто ссылается на карту сам, "
              "показывают аудит и приложение. Без статуса пояснение — слова владельца или участника.", "",
              "| у кого | род | адрес | пояснение | статус |", "|---|---|---|---|---|"]
        L += [f"| {md_cell(whom)} | {md_cell(r.get('rel'))} | `{md_cell(r.get('ref'))}` | "
              f"{md_cell(r.get('why')) if txt(r.get('why')) else 'пояснения пока нет'} | "
              f"{md_cell(claim_words(r.get('claim')))} |" for whom, r in links_]
    else:
        L.append("Связей с другими слоями и методами нет.")
    return "\n".join(L).rstrip() + "\n"


def build_one(path: Path, repo: Path) -> int:
    data, err = load_yaml(path)
    if err or not isinstance(data, dict):
        print(f"не собран: {show(path, repo)} {err or 'пуст или не словарь — исправьте map.yaml'}")
        return EXIT_FINDINGS
    errs = schema_errors("map", data)
    if errs:
        print(f"не собран: {show(path, repo)} не проходит схему — сначала xpm.py check:")
        for pth, msg in errs[:20]:
            print(f"  {fmt_path(pth)}: {msg}")
        if len(errs) > 20:
            print(f"  … и ещё {len(errs) - 20}")
        return EXIT_FINDINGS
    md = render_md(Model(data), path.parent.name, source_hash(data))
    target = path.parent / "map.md"
    old = target.read_text(encoding="utf-8") if target.is_file() else None
    if old == md:
        print(f"без изменений: {show(target, repo)}")
    else:
        target.write_text(md, encoding="utf-8")
        print(f"собран: {show(target, repo)}")
    return EXIT_OK


def cmd_build(maps: list[Path], repo: Path) -> int:
    if not maps:
        print(f"карт нет: в {show(repo / DOCS_XPM, repo)}/ нет */map.yaml")
        return EXIT_OK
    rc = EXIT_OK
    for p in maps:
        rc = max(rc, build_one(p, repo))
    return rc


# ------------------------------------------------------------------ new

def slugify(name: str, limit: int = 48) -> str:
    s = "".join(TRANSLIT.get(ch, ch) for ch in name.lower())
    s = re.sub(r"[^a-z0-9]+", "-", s).strip("-")
    if len(s) > limit:
        s = s[:limit].rsplit("-", 1)[0] if "-" in s[:limit] else s[:limit]
    return s.strip("-")


def yq(s: str) -> str:
    """Строка YAML в двойных кавычках (JSON-строка — валидный YAML)."""
    return json.dumps(s, ensure_ascii=False)


def new_map_text(name: str, modality: str, actor: str) -> str:
    actor_id = slugify(actor, 24).replace("-", "_") or "actor"
    return f"""# Карта процесса-опыта: узлы и связи по схеме .claude/skills/xpm-deep-dive/schemas/map.schema.json.
# Читаемый вид — map.md рядом, его собирает xpm.py build; раскладку и вид строит приложение stit-core-app.
xpm: 4
map:
  name: {yq(name)}
  modality: {modality}
  status: draft
  # system: целевая система — вся деятельность вокруг процесса, а не одно приложение
  # purpose: цель картирования — зачем эта карта
  # position: мыслительная позиция — как кто смотрим на процесс
  # boundary:
  #   start: с чего процесс начинается
  #   end: чем процесс кончается
  # authors: [кто строит карту]
  # refs:                  связи вверх — адрес, род, пояснение: docs/xpm/README.md § Связи
  #   - ref: hm:goal:<карта Карты гипотез>/Ц-1
  #     rel: служит
  #     why: где в процессе достигается цель и почему карта строится под неё
lanes:
  - id: {actor_id}
    name: {yq(actor)}
    kind: актор
nodes: []
"""


def cmd_new(name: str, modality: str, actor: str, repo: Path) -> int:
    base = slugify(name)
    if not base:
        raise UsageError(f"из имени «{name}» не выходит slug: нужны буквы или цифры")
    root = repo / DOCS_XPM
    slug, k = base, 1
    while (root / slug).exists():
        k += 1
        slug = f"{base}-{k}"
    print(f"завожу как `{slug}`")
    folder = root / slug
    folder.mkdir(parents=True)
    path = folder / "map.yaml"
    path.write_text(new_map_text(name, modality, actor), encoding="utf-8")
    print(f"создан: {show(path, repo)}")
    build_one(path, repo)
    print("дальше: паспорт — целевая система, цель, позиция, граница, авторы; что не заполнено, покажет "
          f"xpm.py check {slug}")
    return EXIT_OK


# ------------------------------------------------------------------ prep-pdf

def esc(s) -> str:
    return html.escape(txt(s) if not isinstance(s, str) else s.strip(), quote=True)


def css_string(s: str) -> str:
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"').replace("\n", " ") + '"'


def minutes(m: int) -> str:
    return f"{m // 60}:{m % 60:02d}"


def find_chrome() -> str | None:
    env = os.environ.get("CHROME")
    if env:
        p = shutil.which(env) or (env if Path(env).is_file() else None)
        return p
    for name in ("chromium", "chromium-browser", "google-chrome", "google-chrome-stable"):
        p = shutil.which(name)
        if p:
            return p
    return None


VOWELS = set("аеёиоуыэюяaeiouy")
LONG_WORD = re.compile(r"[А-Яа-яЁё]{13,}")       # длиннее, чем помещается в узкую ячейку


def hyphen_points(w: str) -> list[int]:
    """Места переноса слова: после гласной перед слогом «согласная + гласная» (по-мощь) или между согласными
    (под-твер-жде-ние); в обеих частях — гласная и не меньше двух букв; ь, ъ и й не отрываются от предыдущей буквы."""
    low, pts = w.lower(), []
    for k in range(2, len(w) - 1):
        left, right = low[:k], low[k:]
        a, b = left[-1], right[0]
        if not (a.isalpha() and b.isalpha()) or b in "ьъй" or b in VOWELS:
            continue
        if not (VOWELS & set(left) and VOWELS & set(right)):
            continue
        if (a in VOWELS and right[1] in VOWELS) or a not in VOWELS:
            pts.append(k)
    return pts


def hyphen_at(w: str, limit: int) -> int:
    """Последнее место переноса не дальше limit букв; места нет — 0."""
    pts = [k for k in hyphen_points(w) if k <= limit]
    return pts[-1] if pts else 0


def soft(s: str) -> str:
    """Мягкие переносы в длинных русских словах: узкая ячейка таблицы переносит слово по слогу, а не рвёт его."""
    def put(mt):
        w = mt.group(0)
        out, last = [], 0
        for k in hyphen_points(w):
            out.append(w[last:k])
            last = k
        out.append(w[last:])
        return "­".join(out)
    return LONG_WORD.sub(put, s)


def wrap_label(text: str, chars: int, lines: int = 3) -> list[str]:
    words, out, cur = txt(text).split(), [], ""
    for w in words:
        while len(w) > chars:                       # длинное слово — по своему дефису, по слогу, иначе по пределу
            if cur:
                out.append(cur)
                cur = ""
            dash = w.rfind("-", 0, chars)
            if dash >= 2:
                out.append(w[:dash + 1])
                w = w[dash + 1:]
                continue
            k = hyphen_at(w, chars - 1) or chars - 1
            out.append(w[:k] + "-")
            w = w[k:]
        if not cur:
            cur = w
        elif len(cur) + 1 + len(w) <= chars:
            cur += " " + w
        else:
            out.append(cur)
            cur = w
    if cur:
        out.append(cur)
    if len(out) > lines:
        out = out[:lines]
        out[-1] = (out[-1][: max(1, chars - 1)]).rstrip() + "…"
    return out


def layout_columns(m: Model) -> dict:
    """Столбцы узлов для заготовки карты: ток слева направо, пары синхронного взаимодействия — на одной вертикали,
    `at` — левый предел, узлы одного ряда не делят столбец. Раскладку на холсте строит приложение; здесь — эскиз."""
    ids = list(m.node)
    if not ids:
        return {}
    col = {}
    for i in ids:
        at = m.node[i].get("at")
        col[i] = at if isinstance(at, int) and not isinstance(at, bool) and at >= 0 else 0
    fwd = [(x.src, x.dst) for x in m.links if x.flow and not x.back and x.src in col and x.dst in col
           and x.src != x.dst]
    sync = [(x.src, x.dst) for x in m.links if x.interaction and x.delay is None and x.src in col
            and x.dst in col and x.src != x.dst]
    lag = [(x.src, x.dst) for x in m.links if x.interaction and x.delay is not None and x.src in col
           and x.dst in col and x.src != x.dst]
    corr = [(sid(c.get("event")), sid(c.get("from"))) for c in m.corridors
            if sid(c.get("event")) in col and sid(c.get("from")) in col]
    strip = {i for i in ids if m.node[i].get("type") == "event" and m.node[i].get("role") == "веха"
             and sid(m.node[i].get("attach")) in col}
    cap = len(ids) + 2

    def relax():
        for _ in range(4 * len(ids) + 10):
            changed = False
            for i in strip:                         # веха — в столбце своей точки
                att = sid(m.node[i].get("attach"))
                if col[i] != col[att]:
                    col[i] = col[att]
                    changed = True
            for a, b in fwd + lag:
                if col[b] < col[a] + 1 <= cap:
                    col[b] = col[a] + 1
                    changed = True
            for a, b in sync:
                hi = max(col[a], col[b])
                if col[a] != hi or col[b] != hi:
                    col[a] = col[b] = hi
                    changed = True
            for ev, fr in corr:
                if col[ev] < col[fr] + 1 <= cap:
                    col[ev] = col[fr] + 1
                    changed = True
            if not changed:
                return

    relax()
    has_pred = {b for _, b in fwd + lag} | {a for a, _ in sync} | {b for _, b in sync} | {ev for ev, _ in corr}
    linked = has_pred | {a for a, _ in fwd + lag} | strip
    prev = None
    for i in ids:                                   # исток цепочки — вплотную к первому узлу, который он запускает
        if i not in has_pred and i not in strip:
            succ = [col[b] for a, b in fwd + lag if a == i]
            if succ:
                col[i] = max(col[i], min(succ) - 1)
            elif i not in linked and prev is not None:   # узел без линий — правее предыдущего по порядку хода
                col[i] = max(col[i], col[prev] + 1)
        if i not in strip:
            prev = i
    for _ in range(len(ids) + 5):                   # узлы одного ряда не делят столбец
        relax()
        taken, bumped = set(), False
        for i in ids:
            if i in strip:
                continue
            key = m.row_key(m.node[i])
            while (key, col[i]) in taken and col[i] < cap * 2:
                col[i] += 1
                bumped = True
            taken.add((key, col[i]))
        if not bumped:
            break
    for i in strip:
        col[i] = col[sid(m.node[i].get("attach"))]
    used = sorted(set(col.values()))
    remap = {c: k for k, c in enumerate(used)}
    return {i: remap[c] for i, c in col.items()}


# Знаки заготовки в долях d — диаметра ключевой точки (references/notation.md § Пропорции); единица рисунка — мм.
# Толщины линий и шаг штрихов — в prep.css (.sv-*): линия 0,12 d, штрих 0,7 d, просвет 0,5 d.
D = 3.6
R_POINT = 0.5 * D           # ключевая точка, точка вне контроля и опциональная
R_OPT_ARC = 0.8 * D         # «шляпка» опциональной точки — полуокружность диаметром 1,6 d над точкой
R_TRIGGER = 0.85 * D        # триггер — диагональ 1,7 d
R_EVENT = 0.6 * D           # событие — диагональ 1,2 d
R_WIP = 0.9 * D             # кольцо «в разработке» — 1,8 d
GAP = 0.25 * D              # зазор между концом линии и контуром знака
NAME_SIZE = 0.6 * D         # кегль имени узла; подпись ветки — 0,45 d курсивом
# Ширины знаков листа «Заготовка карты» — по Noto Sans: им Chromium печатает лист там, где системного шрифта
# интерфейса нет (prep.css, --xp-font). Сотые доли кегля, по три цифры на знак, округлены вверх; сняты с файлов
# NotoSans-Regular, -Italic и -Bold. Свес знаков за ширину — у курсива до 0,1 кегля с каждой стороны, у прямых — 0,05.
GLYPHS = ("АБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдежзийклмнопрстуфхцчшщъыьэюяЁё"
          "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
          " .,:;!?«»\"'()-–—·…/№%+=<>[]&*_°#@$€₽„“”‘’")
GLYPH_W = {style: {c: int(w[3 * k: 3 * k + 3]) / 100 for k, c in enumerate(GLYPHS)} for style, w in (
    ("regular", "064062065053070056086059077077062071091075079074061064056063081059075070104105070086065064106064057"
                "060058044059057075049065065053058075064061063062048048051073053064062090091070078060050084056056057"
                "064065064073056052073075034028062053091076079061079063055056074060093059057058057062048062057035062"
                "062026026054026094062061062062042048037062051079053051047058058058058058058058058058058026027027027"
                "027027044051051041023030030033050100027080038102084058058058058033033074056045043065090058058059042"
                "036036018018"),
    ("italic", "057057060048063052079054071071057065085068073068057059051058076053068065096097064080056059099058057055"
               "055046057050085045058058049055070061057058058046088047068049060056088090060073053046079054052050057060"
               "059067052048068068033028057048085071073057073058051051068056086053051054057058046058050032058058026026"
               "050026088058057058058040044034058047073049047045056056056056056056056056056056026026026026026027043048"
               "048040022029029032048096026077036096080058058058058029029068056040043065085056056059043036036018018"),
    ("bold", "069064068057077056095065083083068075095077080075063064058067086067079073108112073091064067107067061063"
             "063048067060088056072072062065085067062066064052056057082058069066097099071085062052088060056060069068"
             "064074056055073077039034067057095082080063080066056058076065097067063058061064052064060039064066031031"
             "062031099066062064064046050044066057086058057049058058058058058058058058058058026029029029029029048062"
             "062048027034034033050100029086042103091058058058058034034075055042043065090058058060052045045022022"),
)}
GLYPH_INK = {"regular": 0.05, "italic": 0.1, "bold": 0.05}


def text_w(text: str, size: float, style: str = "regular") -> float:
    """Ширина строки листа по ширинам знаков Noto Sans (без свеса); незнакомый знак — шириной «Ш»."""
    w = GLYPH_W[style]
    return size * sum(w.get(c, w["Ш"]) for c in text)


def sheet_svg(m: Model | None, prep: dict, gaps: dict | None = None) -> str:
    """Альбомный лист «Заготовка карты»: дорожки карты и участников, узлы карты, место рисовать.

    gaps — запас за столбцом (номер столбца → ширина): подписи веток ромба негде встать, не задев соседей, — лист
    раскладывается заново с запасом за столбцом этого ромба, шагом 0,5 d и не больше 5 d на столбец."""
    gaps = dict(gaps or {})
    W, H = 277.0, 158.0                             # мм: область рисунка на листе A4 альбомом
    label_w = 38.0
    parts = [as_dict(x) for x in as_list(prep.get("participants"))]
    by_lane = {}
    for p in parts:
        ln = sid(p.get("lane"))
        if ln:
            by_lane.setdefault(ln, []).append(p)
    lanes = []                                       # {id, name, sub, rows: [(id, name)], people}
    if m is not None and m.lanes:
        for ln in m.lanes:
            lid = sid(ln.get("id"))
            rows = [(sid(as_dict(r).get("id")), txt(as_dict(r).get("name"))) for r in as_list(ln.get("rows"))
                    if sid(as_dict(r).get("id"))] or [(None, "")]
            sub = [known(ln.get("kind"), LANE_KIND)]
            if ln.get("form") == "машина":
                sub.append("машина")
            if ln.get("external") is True:
                sub.append("внешний")
            lanes.append({"id": lid, "name": m.lane_name(ln), "sub": ", ".join(x for x in sub if x),
                          "rows": rows, "people": by_lane.get(lid, [])})
    on_sheet = {x["id"] for x in lanes}
    extra = []
    for p in parts:                                  # дорожки участников, которых на карте нет (или карты нет)
        ln = sid(p.get("lane"))
        if ln and ln not in on_sheet:
            on_sheet.add(ln)
            extra.append({"id": ln, "name": txt(p.get("role")) or ln, "sub": "нет на карте" if lanes else "",
                          "rows": [(None, "")], "people": by_lane.get(ln, [])})
    lanes += extra
    if not lanes:                                    # ни карты, ни дорожек у участников — дорожка на участника
        for p in parts:
            lanes.append({"id": sid(p.get("id")), "name": txt(p.get("role")), "sub": "",
                          "rows": [(None, "")], "people": [p]})
    lanes.append({"id": None, "name": "+ дорожка", "sub": "кого нашли на сессии", "rows": [(None, "")],
                  "people": [], "blank": True})

    cols = layout_columns(m) if m is not None else {}
    ncol = (max(cols.values()) + 1) if cols else 0
    has_strip = bool(m is not None and (m.stages or any(n.get("role") == "веха" for n in m.nodes)))
    strip_h = 13.0 if has_strip else 4.0           # ряд этапов, под ним — ряд вех
    units = sum(len(x["rows"]) for x in lanes)
    unit_h = max(13.0, min(38.0, (H - strip_h) / max(units, 1)))   # мало дорожек — больше места рисовать
    col_w = (W - label_w) / ncol if ncol else 0
    col_w = max(col_w, 13.5) if ncol else 0
    vw = max(W, label_w + col_w * ncol + sum(gaps.values()))

    def colx(c):                                     # левый край столбца с запасами столбцов левее
        return label_w + col_w * c + sum(v for k, v in gaps.items() if k < c)
    vh = max(H, strip_h + unit_h * units)
    # координаты рядов
    y, lane_y, row_y = strip_h, [], {}
    for x in lanes:
        top = y
        for k, (rid, _) in enumerate(x["rows"]):
            row_y[(x["id"], rid)] = y + unit_h * 0.36
            if k == 0 and x["id"] is not None:
                row_y[(x["id"], None)] = y + unit_h * 0.36
            y += unit_h
        lane_y.append((top, y))
    out = [f'<svg class="sheet-svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {vw:.1f} {vh:.1f}" '
           f'width="{W}mm" height="{H}mm" preserveAspectRatio="xMinYMin meet">',
           f'<defs><marker id="ar" viewBox="0 0 10 9" refX="10" refY="4.5" markerUnits="userSpaceOnUse" '
           f'markerWidth="{0.5 * D:.2f}" markerHeight="{0.45 * D:.2f}" orient="auto-start-reverse">'
           '<path d="M0,0 L10,4.5 L0,9 z" class="sv-arrow"/></marker></defs>']
    # дорожки
    for k, (x, (top, bot)) in enumerate(zip(lanes, lane_y)):
        if k == 0:
            out.append(f'<line class="sv-rule" x1="0" y1="{top:.2f}" x2="{vw:.1f}" y2="{top:.2f}"/>')
        out.append(f'<line class="sv-rule" x1="0" y1="{bot:.2f}" x2="{vw:.1f}" y2="{bot:.2f}"/>')
        cls = "sv-lane sv-lane-blank" if x.get("blank") else "sv-lane"
        ty = top + 4.6
        fit = max(1, min(3, int((bot - top - 3.0) / 3.6)))
        for line in wrap_label(x["name"], int((label_w - 3.0) / 1.9), fit):  # имя — в колонке подписей
            out.append(f'<text class="{cls}" x="1.5" y="{ty:.2f}" font-size="3">{esc(line)}</text>')
            ty += 3.6
        ty += 0.2
        if x["sub"]:
            out.append(f'<text class="sv-sub" x="1.5" y="{ty:.2f}" font-size="2.1">{esc(x["sub"])}</text>')
            ty += 3.0
        for p in x["people"][:3]:
            who = txt(p.get("name")) or txt(p.get("role"))
            for line in wrap_label(who, 24, 1):
                if ty < bot - 1.0:
                    out.append(f'<text class="sv-people" x="1.5" y="{ty:.2f}" font-size="2.1">{esc(line)}</text>')
                    ty += 2.8
        for rid, rname in x["rows"]:
            ry = row_y[(x["id"], rid)] if x["id"] is not None else top + unit_h * 0.36
            if x["id"] is None:
                ry = top + unit_h * 0.36
            out.append(f'<line class="sv-row" x1="{label_w:.1f}" y1="{ry:.2f}" x2="{vw:.1f}" y2="{ry:.2f}"/>')
            if rname:
                out.append(f'<text class="sv-rowname" x="{label_w - 1.2:.1f}" y="{ry + 0.8:.2f}" font-size="2" '
                           f'text-anchor="end">{esc(rname.upper())}</text>')
    out.append(f'<line class="sv-rule" x1="{label_w:.1f}" y1="{strip_h:.2f}" x2="{label_w:.1f}" '
               f'y2="{lane_y[-1][1]:.2f}"/>')

    def cx(i):
        return colx(cols[i]) + col_w * 0.5

    def cy(i):
        n = m.node[i]
        lane, row = m.row_key(n)
        return row_y.get((lane, row), row_y.get((lane, None)))

    if m is not None and cols:
        # этапы
        starts = sorted({cols[sid(s.get("from"))]: txt(s.get("name")) for s in m.stages
                         if sid(s.get("from")) in cols}.items())
        for k, (c, name) in enumerate(starts):
            xx = colx(c) - gaps.get(c - 1, 0) / 2
            span = colx(starts[k + 1][0] if k + 1 < len(starts) else ncol) - colx(c)
            if c > 0:
                out.append(f'<line class="sv-stage" x1="{xx:.2f}" y1="1" x2="{xx:.2f}" y2="{lane_y[-1][1]:.2f}"/>')
            for j, line in enumerate(wrap_label(name.upper(), max(3, int((span - 1.6) / 1.45)), 2)):
                out.append(f'<text class="sv-stagename" x="{xx + 1.2:.2f}" y="{3.6 + j * 2.5:.2f}" font-size="2.3">'
                           f'{esc(line)}</text>')
        drawn = [i for i in cols if cy(i) is not None or m.node[i].get("role") == "веха"]
        pos = {}
        for i in drawn:
            n = m.node[i]
            if n.get("type") == "event" and n.get("role") == "веха" and sid(n.get("attach")) in cols:
                pos[i] = (cx(i), strip_h - 3.0)
            elif cy(i) is not None:
                pos[i] = (cx(i), cy(i))
        def rad(i):                                   # радиус знака узла: до него доходят линии
            n = m.node[i]
            if n.get("type") == "trigger":
                return R_TRIGGER
            if n.get("type") == "event":
                return R_EVENT
            return R_POINT

        # линии тока: выходят из знака справа, входят слева со стрелкой; ответвление развилки уходит вниз (вверх)
        # скруглением сразу за знаком, слияние поворачивает перед знаком цели; возврат — над рядом; у конца — зазор
        # GAP
        splits = {i for i in pos if sum(1 for x in m.out.get(i, []) if x.flow and x.dst in pos) >= 2}
        verticals = []                                # (x, y от, y до, исток) — чужой вертикали избегаем
        labels = []                                   # подписи ветвей: рисуются после линий
        up, down = {}, {}                             # ромб → самая правая вертикаль вверх и вниз сразу за ним
        segs = []                                     # (линия, точки) нарисованных линий — препятствия для подписей
        fan = {}                                      # узел → его линии тока: ветки одного ромба
        for x in m.links:
            if x.src not in pos or x.dst not in pos or x.src == x.dst:
                continue
            (x1, y1), (x2, y2) = pos[x.src], pos[x.dst]
            ra, rb = rad(x.src) + GAP, rad(x.dst) + GAP
            if x.interaction:                           # примыкает сверху и снизу: у опциональной — над «шляпкой»
                ra = max(ra, R_OPT_ARC + GAP) if m.node[x.src].get("optional") is True else ra
                rb = max(rb, R_OPT_ARC + GAP) if m.node[x.dst].get("optional") is True else rb
                dist = max(((x2 - x1) ** 2 + (y2 - y1) ** 2) ** 0.5, 0.01)
                ux, uy = (x2 - x1) / dist, (y2 - y1) / dist
                if dist <= ra + rb:
                    continue
                mark = ' marker-end="url(#ar)"' if not x.sync else ""
                out.append(f'<line class="sv-inter" x1="{x1 + ux * ra:.2f}" y1="{y1 + uy * ra:.2f}" '
                           f'x2="{x2 - ux * rb:.2f}" y2="{y2 - uy * rb:.2f}"{mark}/>')
                segs.append((id(x), [(x1 + ux * ra, y1 + uy * ra), (x2 - ux * rb, y2 - uy * rb)]))
                continue
            cls = "sv-flow sv-dash" if x.dashed else "sv-flow"
            mark = ' marker-end="url(#ar)"'               # стрелка на каждом входе в узел
            branch = m.node[x.src].get("type") == "trigger" and x.label
            r = 0.5 * D
            label_at, rise = None, None               # rise — вертикаль вверх сразу за знаком
            if x.back or x2 < x1 - 0.1:               # возврат: вправо, вверх над рядом, влево, вниз, в знак слева
                yt = min(y1, y2) - min(unit_h * 0.34, 6.5)
                xa, xb = x1 + ra + r, x2 - rb - r
                d = (f"M{x1 + ra:.2f},{y1:.2f} L{xa - r:.2f},{y1:.2f} Q{xa:.2f},{y1:.2f} {xa:.2f},{y1 - r:.2f} "
                     f"L{xa:.2f},{yt + r:.2f} Q{xa:.2f},{yt:.2f} {xa - r:.2f},{yt:.2f} L{xb + r:.2f},{yt:.2f} "
                     f"Q{xb:.2f},{yt:.2f} {xb:.2f},{yt + r:.2f} L{xb:.2f},{y2 - r:.2f} Q{xb:.2f},{y2:.2f} "
                     f"{xb + r:.2f},{y2:.2f} L{x2 - rb:.2f},{y2:.2f}")
                label_at, rise = ("stack", x.src, xa, y1, -1, r, abs(y1 - yt)), xa   # правее подъёма, над рядом
            elif abs(y1 - y2) < 0.1 and any(abs(py - y1) < 0.1 and x1 < px < x2 for j, (px, py) in pos.items()
                                             if j not in (x.src, x.dst)):
                # в своём ряду между концами стоят чужие узлы — линия огибает их сверху, а не протыкает «шампуром»
                yt = y1 - min(unit_h * 0.26, 5.0)
                xa, xb = x1 + ra + r, x2 - rb - r
                d = (f"M{x1 + ra:.2f},{y1:.2f} Q{xa:.2f},{y1:.2f} {xa:.2f},{y1 - r:.2f} "
                     f"L{xa:.2f},{yt + r:.2f} Q{xa:.2f},{yt:.2f} {xa + r:.2f},{yt:.2f} L{xb - r:.2f},{yt:.2f} "
                     f"Q{xb:.2f},{yt:.2f} {xb:.2f},{yt + r:.2f} L{xb:.2f},{y2 - r:.2f} Q{xb:.2f},{y2:.2f} "
                     f"{x2 - rb:.2f},{y2:.2f}")
                label_at, rise = ("top", x.src, xa + r, yt, xb - r), xa             # над верхом, сразу за поворотом
            elif abs(y1 - y2) < 0.1:
                d = f"M{x1 + ra:.2f},{y1:.2f} L{x2 - rb:.2f},{y2:.2f}"
                label_at = ("start", x.src, x1 + ra, y1, x2 - rb, None)
            else:                                     # на другой ряд или дорожку — излом со скруглением 0,5 d
                sy = 1 if y2 > y1 else -1
                r = max(0.2, min(r, abs(y2 - y1) / 2))
                # поворот — в просвете между столбцами, где горизонтали не проходят через чужие узлы, а вертикаль
                # не ложится на чужую; ответвление развилки — как можно ближе к своей точке, слияние — ближе к цели
                c1, c2 = cols[x.src], cols[x.dst]
                lo_y, hi_y = min(y1, y2), max(y1, y2)
                cand = []
                for k in range(c1, max(c1, c2 - 1) + 1):
                    g = colx(k + 1) - gaps.get(k, 0) / 2
                    cross = sum(1 for j, (px, py) in pos.items() if j not in (x.src, x.dst) and (
                        (abs(py - y1) < 0.1 and x1 < px < g) or (abs(py - y2) < 0.1 and g < px < x2)))
                    shared = sum(1 for vx, va, vb, vs in verticals
                                 if abs(vx - g) < 0.1 and vs != x.src and va < hi_y and lo_y < vb)
                    cand.append((cross + 0.5 * shared, k if x.src in splits else -k, g, shared))
                best = min(cand)
                xm = best[2] - (0.9 if best[3] else 0.0)    # общая с чужой линией вертикаль — рядом, а не поверх
                verticals.append((best[2], lo_y, hi_y, x.src))
                d = (f"M{x1 + ra:.2f},{y1:.2f} L{xm - r:.2f},{y1:.2f} Q{xm:.2f},{y1:.2f} {xm:.2f},{y1 + sy * r:.2f} "
                     f"L{xm:.2f},{y2 - sy * r:.2f} Q{xm:.2f},{y2:.2f} {xm + r:.2f},{y2:.2f} L{x2 - rb:.2f},{y2:.2f}")
                if xm - x1 <= col_w + gaps.get(c1, 0):  # ответвление сразу за знаком — подпись вдоль вертикали
                    label_at = ("stack", x.src, xm, y1, sy, r, abs(y2 - y1))
                    rise = xm if sy < 0 else None
                    if sy > 0 and m.node[x.src].get("type") == "trigger":
                        down[x.src] = max(down.get(x.src, xm), xm)
                else:                                 # поворот у цели — подпись над горизонталью сразу за знаком,
                    label_at = ("start", x.src, x1 + ra, y1, xm - r, (xm, sy, r, y2, x2 - rb))
            out.append(f'<path class="{cls}" d="{d}"{mark}/>')
            nums = [float(v) for v in re.findall(r"-?\d+(?:\.\d+)?", d)]
            segs.append((id(x), list(zip(nums[0::2], nums[1::2]))))
            fan.setdefault(x.src, set()).add(id(x))
            if rise is not None and m.node[x.src].get("type") == "trigger":
                up[x.src] = max(up.get(x.src, rise), rise)
            if branch and label_at:
                labels.append((label_at, x.label, id(x)))
        # подписи веток триггера — в начале своей ветки, сразу за ромбом (references/notation.md § Линии, «Место
        # подписи линии»). Рамка подписи с запасом 0,12 d не задевает знаков, имён, других подписей и чужих линий и не
        # пересекает рамок дорожек. Подсказки в PDF нет, поэтому без «…»: у ромба — над линией (у вертикали
        # — справа) одной строкой или в две по словам, потом с другой стороны линии, потом дальше по своей части
        # ветки — там, где линий других веток того же ромба рядом нет; места нет нигде — где задевает меньше всего.
        # Ветка, которая делит ствол с другой веткой ромба и идёт дальше неё, подписана сразу за развилкой, на своей
        # части: две подписи на одном стволе не говорят, какая ветка куда
        chars = max(6, int((col_w - 1.4) / 1.12))
        keep = 0.12 * D                               # запас рамки подписи
        size = 0.45 * D                               # кегль подписи ветки
        # строка над горизонталью и под ней — так, что рамка с запасом не задевает линию (линия — полоса 0,44 мм)
        lift, drop = 0.22 + keep + 0.25 * size + 0.01, 0.22 + keep + 0.8 * size + 0.01
        paths = {key: pts for key, pts in segs if key is not None}

        def tbox(x, y, text, size, anchor="start", style="regular"):
            """Рамка строки: ширина — по знакам Noto Sans со свесом; 0,8 кегля над линией букв, 0,25 под ней."""
            w, ink = text_w(text, size, style), GLYPH_INK[style] * size
            left = x - w / 2 if anchor == "middle" else x - w if anchor == "end" else x
            return left - ink, y - 0.8 * size, left + w + ink, y + 0.25 * size

        def near(px, py, pts, tol=0.35) -> bool:      # точка лежит на ломаной
            for (ax, ay), (bx, by) in zip(pts, pts[1:]):
                vx, vy = bx - ax, by - ay
                t = max(0.0, min(1.0, ((px - ax) * vx + (py - ay) * vy) / ((vx * vx + vy * vy) or 1.0)))
                if (ax + t * vx - px) ** 2 + (ay + t * vy - py) ** 2 < tol * tol:
                    return True
            return False

        # занятое на листе: (рамка, вес, линия, запас); ряд этапов, колонка подписей, край листа и рамки дорожек —
        # без запаса: подпись их только не пересекает
        taken = [((-10.0, -10.0, vw + 10, strip_h), 10, None, 0.0), ((-10.0, -10.0, label_w, vh + 10), 10, None, 0.0),
                 ((vw, -10.0, vw + 10, vh + 10), 10, None, 0.0)]
        taken += [((0.0, bot - 0.05, vw, bot + 0.05), 3, None, 0.0) for _top, bot in lane_y]
        for i, (x0, y0) in pos.items():
            n, r0 = m.node[i], rad(i)
            ring = R_WIP if n.get("wip") is True else r0
            top = y0 - max(ring, R_OPT_ARC if n.get("optional") is True else r0)
            taken.append(((x0 - ring, top, x0 + ring, y0 + ring), 10, None, keep))
            att = sid(n.get("attach"))
            if n.get("role") == "веха" and att in pos and att != i:
                segs.append((None, [(x0, y0 + R_EVENT + GAP), (pos[att][0], pos[att][1] - rad(att) - GAP)]))
            if n.get("edge") in EDGE:
                xe = x0 - r0 - GAP if n.get("edge") == "начало" else x0 + r0 + GAP
                segs.append((None, [(xe, y0), (xe + (-1.5 if n.get("edge") == "начало" else 1.5) * D, y0)]))
            if n.get("type") == "event" and n.get("role") == "веха" and y0 < strip_h:
                taken += [(tbox(x0 + 2.8, y0 + 0.8, line, 1.9, "start", "italic"), 5, None, keep)
                          for line in wrap_label(txt(n.get("name")), chars + 4, 1)]
                continue
            ly = y0 + max(r0, R_POINT) + 3.0
            for line in wrap_label(txt(n.get("name")), chars, 3):
                taken.append((tbox(x0, ly, line, NAME_SIZE, "middle", "bold"), 5, None, keep))
                ly += NAME_SIZE * 1.2
        for key, pts in segs:                         # линии — цепочкой малых рамок по ходу
            for (ax, ay), (bx, by) in zip(pts, pts[1:]):
                steps = max(1, int(((bx - ax) ** 2 + (by - ay) ** 2) ** 0.5 / 0.8))
                taken += [((ax + (bx - ax) * j / steps - 0.22, ay + (by - ay) * j / steps - 0.22,
                            ax + (bx - ax) * j / steps + 0.22, ay + (by - ay) * j / steps + 0.22), 1, key, keep)
                          for j in range(steps + 1)]

        def mine(own, src) -> set:
            """Своя линия подписи и общий с ней ствол других веток того же ромба — не препятствие."""
            sibs, path = fan.get(src, set()) - {own}, paths[own]
            return {k for k, (b, _w, key, _p) in enumerate(taken) if key == own or (
                key in sibs and near((b[0] + b[2]) / 2, (b[1] + b[3]) / 2, path))}

        def clash(boxes, skip) -> float:
            hit = 0.0
            for k, ((bx0, by0, bx1, by1), wgt, _key, pad) in enumerate(taken):
                if k in skip:
                    continue
                for ax0, ay0, ax1, ay1 in boxes:
                    dx = min(ax1 + pad, bx1) - max(ax0 - pad, bx0)
                    dy = min(ay1 + pad, by1) - max(ay0 - pad, by0)
                    if dx > 0 and dy > 0:
                        hit += wgt * dx * dy
            return hit

        def along(own, src) -> list:
            """Места дальше по своей части ветки: по ходу линии, где других веток того же ромба рядом нет; у
            горизонтали — над ней и под ней, у вертикали — справа и слева."""
            others = [paths[k] for k in fan.get(src, set()) - {own}]
            pts, spots = paths[own], []
            for (ax, ay), (bx, by) in zip(pts, pts[1:]):
                length = ((bx - ax) ** 2 + (by - ay) ** 2) ** 0.5
                flat, tall = abs(by - ay) < 0.01, abs(bx - ax) < 0.01
                if length < 0.5 or not (flat or tall):
                    continue
                for j in range(int(length / 2.0) + 1):
                    px, py = ax + (bx - ax) * j * 2.0 / length, ay + (by - ay) * j * 2.0 / length
                    if any(near(px, py, o, 1.2) for o in others):   # своя часть — не у развилки
                        continue
                    if flat:
                        sx, anchor = (px + 0.6, "start") if bx > ax else (px - 0.6, "end")
                        spots += [(sx, py - lift, -1, anchor), (sx, py + drop, 1, anchor)]
                    else:
                        g = 1 if by > ay else -1
                        spots += [(px + 0.7, py, g, "start"), (px - 0.7, py, g, "end")]
            return spots

        def run(pts, x, y, ux, uy) -> float:
            """Сколько ломаная pts идёт от точки (x, y) по направлению (ux, uy), шагом 0,25."""
            s = 0.0
            while s < 400 and near(x + ux * s, y + uy * s, pts):
                s += 0.25
            return s

        def ahead(own, src, x, y, ux, uy, length) -> bool:
            """Ветка делит ствол с другой веткой ромба и идёт дальше неё: от середины подписи у начала (x, y) по ходу
            линии другая ветка лежит под подписью и ещё на скругление дальше, а своя идёт по стволу дальше неё."""
            far = run(paths[own], x, y, ux, uy)
            return any(length / 2 + 0.5 * D <= run(paths[k], x, y, ux, uy) < far - 0.5
                       for k in fan.get(src, set()) - {own})

        def split2(text: str):
            words = text.split()
            if len(words) < 2:
                return None
            cut = min(range(1, len(words)), key=lambda i: max(len(" ".join(words[:i])), len(" ".join(words[i:]))))
            return [" ".join(words[:cut]), " ".join(words[cut:])]

        tight = set()                                 # ромбы, подписям которых чистого места не нашлось

        def place(skip, text, spots, src=None):
            """Места по порядку: на каждом — одной строкой, потом в две по словам; первое, что ничего не задевает,
            иначе — где задевает меньше всего."""
            best = None
            for x, y, grow, anchor in spots:         # grow: строки растут вверх (-1) или вниз (1) от строки у линии
                for lines in (([text], split2(text)) if split2(text) else ([text],)):
                    ys = [y - 2.0 * (len(lines) - 1 - j) if grow < 0 else y + 2.0 * j for j in range(len(lines))]
                    boxes = [tbox(x, yy, line, size, anchor, "italic") for yy, line in zip(ys, lines)]
                    cost = clash(boxes, skip)
                    if best is None or cost < best[0]:
                        best = (cost, x, ys, lines, anchor, boxes)
                    if cost == 0:
                        break
                if best[0] == 0:
                    break
            if best[0] > 0 and src is not None:
                tight.add(src)
            _, x, ys, lines, anchor, boxes = best
            taken.extend((b, 5, None, keep) for b in boxes)
            for yy, line in zip(ys, lines):
                out.append(f'<text class="sv-branch" x="{x:.2f}" y="{yy:.2f}" font-size="{size:.2f}" '
                           f'text-anchor="{anchor}">{esc(line)}</text>')

        kinds = {"stack": 0, "start": 1, "top": 2}
        for spec, label, own in sorted(labels, key=lambda t: (kinds[t[0][0]],
                                                              t[0][6] if t[0][0] == "stack" else t[0][4])):
            text, src = txt(label).strip("«»\"' "), spec[1]
            at = pos[src][0] + rad(src) + keep + 0.2      # сразу за правой вершиной ромба
            w = text_w(text, size, "italic")
            if spec[0] == "stack":                    # ветка сворачивает сразу за ромбом — у вертикали справа, слева
                _, _, xm, y1, sy, r, _dy = spec
                y0 = y1 + sy * (r + 1.8) + (0.6 if sy > 0 else 0)
                spots = [(xm + 0.7, y0, sy, "start"), (xm - 0.7, y0, sy, "end")]
                mid = (xm, y0 - 0.275 * size, 0, sy, 1.05 * size)
            elif spec[0] == "start":                  # ветка уходит по ряду — над линией правее подъёмов, под ней
                _, _, _x0, y1, _x_end, _turn = spec
                spots = [(max(at, up.get(src, 0.0) + 0.7), y1 - lift, -1, "start"),
                         (max(at, down.get(src, 0.0) + 0.7), y1 + drop, 1, "start")]
                mid = (spots[0][0] + w / 2, y1, 1, 0, w)
            else:                                     # обход сверху — над верхом сразу за поворотом, под ним
                _, _, x0, yt, _x_end = spec
                spots = [(x0 + 0.6, yt - lift, -1, "start"), (x0 + 0.6, yt + drop, 1, "start")]
                mid = (x0 + 0.6 + w / 2, yt, 1, 0, w)
            rest = along(own, src)
            if rest and ahead(own, src, *mid):        # общий ствол, ветка идёт дальше — подпись за развилкой
                spots = []
            place(mine(own, src), text, spots + rest, src)
        for i, (x0, y0) in pos.items():               # ножки вех к точкам: точечные, без стрелки
            n = m.node[i]
            att = sid(n.get("attach"))
            if n.get("role") == "веха" and att in pos and att != i:
                ax, ay = pos[att]
                top = ay - rad(att) - GAP - (R_OPT_ARC - R_POINT if m.node[att].get("optional") is True else 0)
                out.append(f'<line class="sv-inter" x1="{x0:.2f}" y1="{y0 + R_EVENT + GAP:.2f}" x2="{ax:.2f}" '
                           f'y2="{top:.2f}"/>')
        # узлы; имя точки, вопрос триггера и имя события — одним кеглем 0,6 d и одной жирностью; chars — выше
        for i, (x0, y0) in pos.items():
            n = m.node[i]
            t = n.get("type")
            if t == "point":
                if n.get("optional") is True:             # «шляпка» обхода над точкой обычного размера
                    out.append(f'<path class="sv-opt" d="M{x0 - R_OPT_ARC:.2f},{y0:.2f} A{R_OPT_ARC:.2f},{R_OPT_ARC:.2f} '
                               f'0 0 1 {x0 + R_OPT_ARC:.2f},{y0:.2f}"/>')
                if n.get("wip") is True:
                    out.append(f'<circle class="sv-wip" cx="{x0:.2f}" cy="{y0:.2f}" r="{R_WIP:.2f}"/>')
                cls = "sv-point-out" if n.get("control") == "вне контроля" else "sv-point"
                out.append(f'<circle class="{cls}" cx="{x0:.2f}" cy="{y0:.2f}" r="{rad(i):.2f}"/>')
            else:
                r = rad(i)
                out.append(f'<path class="sv-diamond" d="M{x0:.2f},{y0 - r:.2f} L{x0 + r:.2f},{y0:.2f} '
                           f'L{x0:.2f},{y0 + r:.2f} L{x0 - r:.2f},{y0:.2f} z"/>')
            # номера точки и кода события и триггера на листе нет: узел называют по имени, id — в данных и адресах
            if n.get("edge") == "начало":               # граница: процесс входит в карту — стрелка 1,5 d слева
                xe = x0 - rad(i) - GAP
                out.append(f'<line class="sv-flow sv-edge" x1="{xe - 1.5 * D:.2f}" y1="{y0:.2f}" x2="{xe:.2f}" '
                           f'y2="{y0:.2f}" marker-end="url(#ar)"/>')
            elif n.get("edge") == "продолжение":        # граница: карта обрезана — стрелка 1,5 d справа за точкой
                xe = x0 + rad(i) + GAP
                out.append(f'<line class="sv-flow sv-edge" x1="{xe:.2f}" y1="{y0:.2f}" x2="{xe + 1.5 * D:.2f}" '
                           f'y2="{y0:.2f}" marker-end="url(#ar)"/>')
            ly = y0 + max(rad(i), R_POINT) + 3.0
            if t == "event" and n.get("role") == "веха" and y0 < strip_h:
                lines = wrap_label(txt(n.get("name")), chars + 4, 1)
                for line in lines:
                    out.append(f'<text class="sv-mname" x="{x0 + 2.8:.2f}" y="{y0 + 0.8:.2f}" font-size="1.9">'
                               f'{esc(line)}</text>')
                continue
            for line in wrap_label(txt(n.get("name")), chars, 3):
                out.append(f'<text class="sv-name" x="{x0:.2f}" y="{ly:.2f}" font-size="{NAME_SIZE:.2f}" '
                           f'text-anchor="middle">{esc(line)}</text>')
                ly += NAME_SIZE * 1.2
    out.append("</svg>")
    if m is not None and cols:
        grow = {cols[t]: gaps.get(cols[t], 0) + 0.5 * D for t in tight if gaps.get(cols[t], 0) < 5 * D}
        if grow:                                     # тесно — запас за столбцом ромба и раскладка заново
            return sheet_svg(m, prep, {**gaps, **grow})
    return "\n".join(out)


def material_names(repo: Path) -> dict:
    """Имена материалов из docs/business/material.md, slug → name: PDF называет материал словами, адрес — под ним.
    Файла или строки нет — пусто, и PDF показывает адрес."""
    try:
        lines = (repo / MATERIALS).read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeDecodeError):
        return {}
    out, cols = {}, None
    for line in lines:
        if not line.lstrip().startswith("|"):
            cols = None
            continue
        cells = [c.strip() for c in re.split(r"(?<!\\)\|", line.strip().strip("|"))]
        if cols is None:
            cols = [c.strip("` ").lower() for c in cells]
            continue
        if "slug" not in cols or "name" not in cols or len(cells) != len(cols) or set("".join(cells)) <= set("-: "):
            continue
        slug, name = cells[cols.index("slug")].strip("` "), txt(cells[cols.index("name")]).replace("\\|", "|")
        if SLUG.match(slug) and name and not name.startswith("<"):
            out[slug] = name
    return out


def prep_html(prep: dict, m: Model | None, map_rel: str, materials: dict | None = None) -> str:
    frame = as_dict(prep.get("frame"))
    session = as_dict(prep.get("session"))
    passport = m.passport if m is not None else {}
    pb = as_dict(passport.get("boundary"))
    fb = as_dict(frame.get("boundary"))

    def fr(key):
        return txt(frame.get(key)) or txt(passport.get(key))

    modality = frame.get("modality") or passport.get("modality")
    perspective = frame.get("perspective") or passport.get("perspective")
    participants = [as_dict(x) for x in as_list(prep.get("participants"))]
    pid = {sid(p.get("id")): p for p in participants}
    blocks = [as_dict(x) for x in as_list(prep.get("blocks"))]
    nq = sum(len(as_list(b.get("questions"))) for b in blocks)
    title = txt(prep.get("title")) or "Подготовка к сессии"
    map_name = txt(passport.get("name"))

    def person(p):
        return " — ".join(x for x in (txt(p.get("role")), txt(p.get("name"))) if x)

    def lane_word(ln):
        if not ln:
            return '<span class="muted">—</span>'
        if m is not None and ln in m.lane:
            return esc(m.lane_name(ln))
        return f'{esc(ln)} <span class="muted">(нет на карте)</span>'

    def ul(items, cls="list"):
        items = [x for x in items if x]
        return f'<ul class="{cls}">' + "".join(f"<li>{x}</li>" for x in items) + "</ul>" if items else ""

    def checklist(items):
        return ('<ul class="check">' + "".join(f'<li><span class="box"></span><span>{esc(x)}</span></li>'
                                                for x in items) + "</ul>") if items else ""

    B = []
    # титул
    facts = [("Цель карты", fr("purpose")),
             ("Модальность", known(modality, MODALITY)),
             ("Мыслительная позиция", fr("position")),
             ("Целевая система", fr("system")),
             ("Ведущий участник", txt(frame.get("lead"))),
             ("Чей опыт подробно", txt(frame.get("detail"))),
             ("Глубина", known(frame.get("depth"), DEPTH)),
             ("Перспектива", known(perspective, PERSPECTIVE)),
             ("Граница — начало", txt(fb.get("start")) or txt(pb.get("start"))),
             ("Граница — конец", txt(fb.get("end")) or txt(pb.get("end"))),
             ("Когда", txt(session.get("when"))),
             ("Длительность", f"{session['duration']} минут" if isinstance(session.get("duration"), int) else ""),
             ("Формат", known(session.get("format"), FORMAT)),
             ("Ведущий", txt(session.get("facilitator"))),
             ("Картограф", txt(session.get("cartographer")))]
    grid = "".join(f'<div class="kv"><div class="k">{esc(k)}</div><div class="v">{esc(v) if v else "<span class=muted>—</span>"}</div></div>'
                   for k, v in facts)
    sub = []
    if map_name:
        sub.append(f"Карта «{esc(map_name)}»")
    else:
        sub.append(f"Карта {esc(sid(prep.get('map')) or '')}")
    if known(modality, MODALITY):
        sub.append(esc(modality))
    counts = (f"Участников {len(participants)} · блоков вопросов {len(blocks)} · вопросов {nq} · "
              f"гипотез {len(as_list(prep.get('hypotheses')))}")
    toc = []

    def cover():
        items = "".join(f'<li><span class="toc-n">{n_}</span><span>{esc(t_)}</span></li>' for n_, t_ in toc)
        items += ('<li><span class="toc-n">—</span><span>Заготовка карты — альбомный лист, на нём рисуют во время '
                  'сессии</span></li>')
        return f"""<section class="cover">
<div class="kicker">Подготовка к сессии картирования · карта процесса-опыта</div>
<h1>{esc(title)}</h1>
<div class="cover-sub">{' · '.join(sub)}</div>
<div class="cover-grid">{grid}</div>
<div class="cover-toc"><div class="k">в документе</div><ol>{items}</ol></div>
<div class="cover-foot"><div>{counts}</div>
<div class="muted">Карта — {esc(map_rel)}.</div></div>
</section>"""

    def sec(title_, body, cls=""):
        toc.append((len(toc) + 1, title_))
        return (f'<section class="sec {cls}"><h2><span class="num">{len(toc)}</span>{esc(title_)}</h2>'
                f'{body}</section>')

    # что знаем о бизнесе
    bz = as_dict(prep.get("business"))
    body = ""
    if txt(bz.get("summary")):
        body += f'<p class="lead">{esc(bz.get("summary"))}</p>'
    fl = [as_dict(x) for x in as_list(bz.get("facts"))]
    if fl:
        def source_cell(addr):                       # материал — именем из реестра, адрес — под ним
            name = as_dict(materials).get(addr.rsplit(":", 1)[-1]) if isinstance(addr, str) else None
            return (f'{esc(name)}<div class="muted small">{esc(addr)}</div>' if name
                    else f'<span class="muted">{esc(addr)}</span>')
        body += ('<h3>Что знаем</h3><table class="tbl facts"><colgroup><col style="width:66%"><col style="width:34%">'
                 '</colgroup><thead><tr><th>факт</th><th>откуда</th></tr></thead><tbody>' +
                 "".join(f'<tr><td>{esc(f.get("text"))}</td><td>{source_cell(f.get("source"))}</td></tr>'
                         for f in fl) + "</tbody></table>")
    gaps = texts(bz.get("gaps"))
    if gaps:
        body += '<h3>Чего не знаем — спросить до сессии или в её начале</h3>' + checklist(gaps)
    if body:
        B.append(sec("Что знаем о бизнесе и чего не знаем", body))

    # луковица
    onion = sorted([as_dict(x) for x in as_list(prep.get("onion")) if isinstance(as_dict(x).get("ring"), int)],
                   key=lambda r: r["ring"])
    if onion:
        n = max(r["ring"] for r in onion)
        size, c0 = 56.0, 28.0
        rmax = c0 - 0.8
        svg = [f'<svg class="onion-svg" viewBox="0 0 {size} {size}" width="{size}mm" height="{size}mm" '
               'xmlns="http://www.w3.org/2000/svg">']
        for k in range(n, 0, -1):
            r = rmax * k / n
            svg.append(f'<circle class="on-ring on-ring-{k % 2}" cx="{c0}" cy="{c0}" r="{r:.2f}"/>')
        for k in range(1, n + 1):
            r_in, r_out = rmax * (k - 1) / n, rmax * k / n
            yy = c0 - (r_in + r_out) / 2 + 1.2 if k > 1 else c0 + 1.3
            svg.append(f'<text class="on-num" x="{c0}" y="{yy:.2f}" font-size="3.6" text-anchor="middle">{k}</text>')
        svg.append("</svg>")
        rows = "".join(f'<div class="ring"><div class="ring-n">{r["ring"]}</div><div>'
                       f'{esc(", ".join(texts(r.get("who"))))}</div></div>' for r in onion)
        body = (f'<div class="onion"><div>{"".join(svg)}</div><div class="rings">'
                f'<div class="muted small">Ближе к центру — сильнее влияние на процесс.</div>{rows}</div></div>')
        B.append(sec("Луковица заинтересованных лиц", body))

    # участники
    if participants:
        trs = []
        for p in participants:
            role = f'<div class="strong">{esc(p.get("role"))}</div>'
            if txt(p.get("name")):
                role += f'<div class="muted">{esc(p.get("name"))}</div>'
            srole = known(p.get("session_role"), SESSION_ROLE)
            trs.append(f'<tr><td>{role}</td><td>{lane_word(sid(p.get("lane")))}</td><td>{esc(p.get("area"))}</td>'
                       f'<td>{esc(srole) or "—"}</td><td>{ul([esc(x) for x in texts(p.get("ask"))], "list tight")}'
                       f'</td><td>{ul([esc(x) for x in texts(p.get("dig"))], "list tight")}</td></tr>')
        body = ('<table class="tbl people"><colgroup><col style="width:15%"><col style="width:13%">'
                '<col style="width:16%"><col style="width:14%"><col style="width:22%"><col style="width:20%">'
                '</colgroup><thead><tr><th>роль</th><th>дорожка</th><th>за какой участок отвечает</th>'
                '<th>роль на сессии</th><th>что спросить</th><th>куда копать</th></tr></thead><tbody>' +
                "".join(trs) + "</tbody></table>")
        B.append(sec("Участники", body))

    # план по минутам
    agenda = [as_dict(x) for x in as_list(prep.get("agenda"))]
    if agenda:
        t, trs = 0, []
        for a in agenda:
            mins = a.get("minutes") if isinstance(a.get("minutes"), int) else 0
            trs.append(f'<tr><td class="num-cell">{minutes(t)}–{minutes(t + mins)}</td>'
                       f'<td class="num-cell">{mins}</td><td class="strong">{esc(a.get("topic"))}</td>'
                       f'<td class="muted">{esc(a.get("goal"))}</td></tr>')
            t += mins
        dur = session.get("duration") if isinstance(session.get("duration"), int) else None
        note = f"Всего {t} мин" + (f" из {dur}" if dur else "")
        if dur and dur != t:
            note += f" — план {'длиннее' if t > dur else 'короче'} сессии на {abs(t - dur)} мин"
        body = ('<table class="tbl agenda"><colgroup><col style="width:15%"><col style="width:7%">'
                '<col style="width:38%"><col style="width:40%"></colgroup><thead><tr><th>время</th><th>мин</th>'
                '<th>тема</th><th>зачем</th></tr></thead><tbody>' + "".join(trs) +
                f'</tbody></table><div class="muted small after">{esc(note)}</div>')
        B.append(sec("План по минутам", body))

    # вопросы
    if blocks:
        body = ""
        for k, b in enumerate(blocks, 1):
            fors = [person(pid[sid(x)]) if sid(x) in pid else f"{sid(x)} (нет среди участников)"
                    for x in as_list(b.get("for"))]
            qs = []
            for j, q in enumerate([as_dict(x) for x in as_list(b.get("questions"))], 1):
                probes = "".join(f'<li>{esc(x)}</li>' for x in texts(q.get("probes")))
                fills = [f for f in as_list(q.get("fills")) if f in FILLS]
                tags = "".join(f'<span class="tag{" tag-barrier" if f == "barriers" else ""}">{FILLS[f]}</span>'
                               for f in fills)
                parts_ = []
                if tags:
                    parts_.append(f'<span class="muted">закрывает:</span> {tags}')
                if txt(q.get("why")):
                    parts_.append(f'<span class="q-why">зачем: {esc(q.get("why"))}</span>')
                meta = f'<div class="q-meta">{"<span class=q-sep></span>".join(parts_)}</div>' if parts_ else ""
                qs.append(f'<li class="q"><div class="q-head"><span class="box"></span><span class="q-n">{k}.{j}</span>'
                          f'<span class="q-text">{esc(q.get("text"))}</span></div>'
                          f'{"<ul class=probes>" + probes + "</ul>" if probes else ""}{meta}</li>')
            who = f'<div class="block-for">кому: {esc(", ".join(fors))}</div>' if fors else ""
            body += (f'<div class="block"><div class="block-head"><span class="block-n">Блок {k}</span>'
                     f'<span class="block-title">{esc(b.get("title"))}</span></div>{who}<ol class="qs">{"".join(qs)}'
                     '</ol></div>')
        B.append(sec("Вопросы по участкам процесса", body))

    # гипотезы
    hyps = [as_dict(x) for x in as_list(prep.get("hypotheses"))]
    if hyps:
        trs = []
        for k, h_ in enumerate(hyps, 1):
            kind = HYP_KIND.get(h_.get("kind"), "")
            kcls = ' class="kind-barrier"' if h_.get("kind") == "barrier" else ""
            trs.append(f'<tr><td class="num-cell">{k}</td><td>{esc(h_.get("text"))}</td><td{kcls}>{esc(kind) or "—"}'
                       f'</td><td class="muted">{esc(h_.get("check"))}</td><td class="verdict"><span class="box"></span>да '
                       '<span class="box"></span>нет</td></tr>')
        body = ('<table class="tbl hyps"><colgroup><col style="width:5%"><col style="width:38%"><col style="width:11%">'
                '<col style="width:31%"><col style="width:15%"></colgroup><thead><tr><th>№</th><th>гипотеза</th>'
                '<th>о чём</th><th>как проверить на сессии</th><th>подтвердилась</th></tr></thead><tbody>' +
                "".join(trs) + "</tbody></table>")
        B.append(sec("Гипотезы к проверке", body))

    mats = texts(prep.get("materials"))
    if mats:
        B.append(sec("Что попросить заранее", checklist(mats)))
    memo = texts(prep.get("memo"))
    if memo:
        B.append(sec("Памятка ведущему", '<ol class="memo">' + "".join(f"<li>{esc(x)}</li>" for x in memo) + "</ol>"))

    # заготовка карты — альбомный лист
    sheet_sub = []
    if map_name:
        sheet_sub.append(f"по карте «{esc(map_name)}»: её дорожки и узлы")
    else:
        sheet_sub.append("карты ещё нет: дорожки — по участникам")
    if known(modality, MODALITY):
        sheet_sub.append(esc(modality))
    others = [person(p) for p in participants if not sid(p.get("lane"))]
    if others:
        sheet_sub.append("на сессии также: " + esc(", ".join(others)))
    legend = ('<div class="sheet-legend">'
              '<span><svg viewBox="0 0 6 6" class="lg"><circle cx="3" cy="3" r="2" class="sv-point"/></svg>ключевая точка</span>'
              '<span><svg viewBox="0 0 6 6" class="lg"><circle cx="3" cy="3" r="2" class="sv-point-out"/></svg>вне контроля</span>'
              '<span><svg viewBox="0 0 8 6" class="lg lg-w"><path d="M1.2,4.4 A2.8,2.8 0 0 1 6.8,4.4" class="sv-opt"/><circle cx="4" cy="4.4" r="1.6" class="sv-point"/></svg>опциональная</span>'
              '<span><svg viewBox="0 0 6 6" class="lg"><path d="M3,0.4 L5.6,3 L3,5.6 L0.4,3 z" class="sv-diamond"/></svg>триггер · событие</span>'
              '<span><svg viewBox="0 0 12 6" class="lg lg-w2"><line x1="0" y1="3" x2="12" y2="3" class="sv-flow"/></svg>линия тока</span>'
              '<span><svg viewBox="0 0 12 6" class="lg lg-w2"><line x1="0" y1="3" x2="12" y2="3" class="sv-flow sv-dash"/></svg>переход не обеспечен</span>'
              '<span><svg viewBox="0 0 12 6" class="lg lg-w2"><line x1="0" y1="3" x2="12" y2="3" class="sv-inter"/></svg>взаимодействие</span>'
              '<span><svg viewBox="0 0 6 6" class="lg"><path d="M1,1 L5,5 M5,1 L1,5" class="lg-barrier"/></svg>барьер — отметить на сессии</span>'
              '</div>')
    B.append(f"""<section class="sheet">
<div class="sheet-head"><div class="sheet-title">Заготовка карты</div><div class="sheet-sub">{' · '.join(sheet_sub)}</div></div>
<div class="sheet-box">{sheet_svg(m, prep)}</div>
{legend}
</section>""")
    B.insert(0, cover())
    return "\n".join(B)


AUDIENCES = ("facilitator", "participants")
MODALITY_RESULT = {"как есть": "как процесс идёт сейчас — на деле, а не по регламенту",
                   "как будет": "каким процесс станет после изменений",
                   "гибрид": "как процесс идёт сейчас и что в нём поменяем"}
METHOD_TALK = (
    "Мы вместе нарисуем процесс шаг за шагом — от первого обращения до результата: кто в нём участвует, где люди "
    "встречаются и принимают решения, что передают друг другу и что мешает на каждом шаге. Рассказывайте, как есть, "
    "а не как написано в регламенте, и лучше всего — случаями из жизни: «вот на прошлой неделе было так». "
    "Ошибиться нельзя: «не знаю» и «бывает по-разному» — нормальные ответы, такие места мы отметим и уточним позже. "
    "Оцениваем процесс, а не людей. Встречу записываем, чтобы при разборе ничего не потерять.")


def participants_html(prep: dict, m: Model | None) -> str:
    """Документ участникам встречи — рассылают заранее: когда и как встречаемся, зачем, кто участвует, план, что
    принести, как пройдёт разговор. Вопросов, гипотез, памятки ведущему и кухни подготовки в нём нет."""
    frame, session = as_dict(prep.get("frame")), as_dict(prep.get("session"))
    passport = m.passport if m is not None else {}
    fb, pb = as_dict(frame.get("boundary")), as_dict(passport.get("boundary"))
    title = txt(prep.get("title")) or "Встреча по карте процесса"
    modality = frame.get("modality") or passport.get("modality")
    purpose = txt(frame.get("purpose")) or txt(passport.get("purpose"))
    start, end = txt(fb.get("start")) or txt(pb.get("start")), txt(fb.get("end")) or txt(pb.get("end"))
    facts = [("Когда", txt(session.get("when"))),
             ("Формат", known(session.get("format"), FORMAT)),
             ("Сколько длится", f"{session['duration']} минут" if isinstance(session.get("duration"), int) else "")]
    grid = "".join(f'<div class="kv"><div class="k">{esc(k)}</div><div class="v">{esc(v)}</div></div>'
                   for k, v in facts if v)
    B = [f"""<section class="lead-block">
<div class="kicker">Участникам встречи · карта процесса</div>
<h1 class="doc-title">{esc(title)}</h1>
<div class="facts-row">{grid}</div>
</section>"""]
    num = 0

    def sec(title_, body):
        nonlocal num
        num += 1
        return f'<section class="sec"><h2><span class="num">{num}</span>{esc(title_)}</h2>{body}</section>'

    body = ""
    if purpose:
        body += f'<p class="lead">{esc(purpose)}</p>'
    result = MODALITY_RESULT.get(modality, "как устроен процесс")
    body += (f'<p class="after">В итоге у нас будет карта процесса{(" «" + esc(passport["name"]) + "»") if txt(passport.get("name")) else ""}: '
             f'{esc(result)}. По ней видно, где процесс теряет людей и время и что стоит поменять первым.</p>')
    if start or end:
        body += ('<div class="bounds">'
                 + (f'<div class="kv"><div class="k">начинаем с</div><div class="v">{esc(start)}</div></div>' if start else "")
                 + (f'<div class="kv"><div class="k">заканчиваем на</div><div class="v">{esc(end)}</div></div>' if end else "")
                 + "</div>")
    B.append(sec("Зачем встречаемся и что получится", body))

    people = [as_dict(x) for x in as_list(prep.get("participants"))]
    if people:
        trs = "".join(f'<tr><td><div class="strong">{esc(p.get("role"))}</div>'
                      f'{"<div class=muted>" + esc(p.get("name")) + "</div>" if txt(p.get("name")) else ""}</td>'
                      f'<td>{esc(p.get("area"))}</td></tr>' for p in people)
        B.append(sec("Кто участвует", '<table class="tbl"><colgroup><col style="width:38%"><col style="width:62%">'
                                      '</colgroup><thead><tr><th>кто</th><th>за какой участок процесса отвечает</th>'
                                      f'</tr></thead><tbody>{trs}</tbody></table>'))

    agenda = [as_dict(x) for x in as_list(prep.get("agenda"))]
    if agenda:
        t, trs = 0, []
        for a in agenda:
            mins = a.get("minutes") if isinstance(a.get("minutes"), int) else 0
            trs.append(f'<tr><td class="num-cell">{minutes(t)}–{minutes(t + mins)}</td><td class="num-cell">{mins}</td>'
                       f'<td class="strong">{esc(a.get("topic"))}</td></tr>')
            t += mins
        B.append(sec("План встречи", '<table class="tbl agenda"><colgroup><col style="width:16%"><col style="width:9%">'
                                     '<col style="width:75%"></colgroup><thead><tr><th>время</th><th>мин</th><th>тема</th>'
                                     f'</tr></thead><tbody>{"".join(trs)}</tbody></table>'
                                     f'<div class="muted small after">Всего {t} мин</div>'))

    mats = texts(prep.get("materials"))
    if mats:
        B.append(sec("Что подготовить и принести",
                     '<p class="muted after-0">Если что-то из списка есть под рукой — пришлите заранее или '
                     'возьмите на встречу.</p><ul class="check">' +
                     "".join(f'<li><span class="box"></span><span>{esc(x)}</span></li>' for x in mats) + "</ul>"))
    talk = prep.get("talk") if isinstance(prep.get("talk"), str) and prep.get("talk").strip() else METHOD_TALK
    B.append(sec("Как пройдёт разговор", f'<div class="talk">{esc(talk)}</div>'))
    return "\n".join(B)


def hyphenate_html(doc: str) -> str:
    """Мягкие переносы в тексте HTML вне SVG: узкие ячейки переносят длинные слова по слогу."""
    parts = re.split(r"(<svg\b.*?</svg>)", doc, flags=re.S)
    for k in range(0, len(parts), 2):
        parts[k] = re.sub(r">([^<]+)<", lambda mt: ">" + soft(mt.group(1)) + "<", parts[k])
    return "".join(parts)


def cells_atomic(doc: str) -> str:
    """Содержимое ячейки — неразрывный блок: строка таблицы целиком переходит на следующий лист."""
    return re.sub(r"<td([^>]*)>(.*?)</td>", r'<td\1><div class="cell">\2</div></td>', doc, flags=re.S)


def render_prep(prep: dict, m: Model | None, map_rel: str, audience: str = "facilitator",
                materials: dict | None = None) -> str:
    template = (PREP_ASSETS / "prep.html").read_text(encoding="utf-8")
    css = (PREP_ASSETS / "prep.css").read_text(encoding="utf-8")
    title = txt(prep.get("title")) or "Подготовка к сессии"
    running = short(title, 90)
    page_css = (f"@page {{ @bottom-left {{ content: {css_string(running)}; }} "
                f"@bottom-right {{ content: \"стр. \" counter(page) \" из \" counter(pages); }} }}\n"
                f"@page sheet {{ @bottom-left {{ content: {css_string(running)}; }} "
                f"@bottom-right {{ content: \"стр. \" counter(page) \" из \" counter(pages); }} }}\n")
    if audience == "participants":
        body = participants_html(prep, m)
    else:
        body = prep_html(prep, m, map_rel, materials)
        page_css += "@page :first { @bottom-left { content: none; } @bottom-right { content: none; } }"
    body = hyphenate_html(cells_atomic(body))
    out = template
    for key, val in (("title", esc(title)), ("css", css), ("page_css", page_css), ("body", body)):
        out = out.replace("{{" + key + "}}", val)
    return out.replace('<main class="prep">', f'<main class="prep prep-{audience}">')


def resolve_prep(arg: str, repo: Path) -> Path:
    for c in (Path(arg), repo / arg):
        if c.is_file():
            return c.resolve()
        if c.is_dir() and (c / "prep.yaml").is_file():
            return (c / "prep.yaml").resolve()
    if SLUG.match(arg):
        p = repo / STATE_XPM / arg / "prep.yaml"
        if p.is_file():
            return p.resolve()
    raise UsageError(f"подготовка «{arg}» не найдена: нет файла {arg}, папки с prep.yaml и "
                     f"{show(repo / STATE_XPM / arg / 'prep.yaml', repo)}")


def load_prep(path: Path, repo: Path):
    """→ (prep, модель карты или None, путь карты для титула, предупреждения); не читается, не по схеме или без
    участников и вопросов — PrepError."""
    data, err = load_yaml(path)
    if err or not isinstance(data, dict):
        raise PrepError(err or "пуст или не словарь — нужна подготовка по схеме prep.schema.json")
    errs = schema_errors("prep", data)
    if errs:
        raise PrepError("не проходит схему prep.schema.json", [f"{fmt_path(p)}: {msg}" for p, msg in errs])
    gaps = prep_gaps(data)
    if gaps:
        raise PrepError("заполнен не до конца", gaps)
    warn = []
    slug = sid(data.get("map")) or ""
    m, map_rel = None, f"docs/xpm/{slug}/map.yaml (ещё не заведена)"
    for cand in (path.parent / "map.yaml", repo / DOCS_XPM / slug / "map.yaml"):
        if cand.is_file():
            mdata, merr = load_yaml(cand)
            if merr or not isinstance(mdata, dict):
                warn.append(f"заготовка без узлов: карта {show(cand, repo)} {merr or 'пуста или не словарь'}")
            else:
                if schema_errors("map", mdata):
                    warn.append(f"карта {show(cand, repo)} не проходит схему — заготовка по тому, что читается "
                                "(xpm.py check)")
                m = Model(mdata)
                map_rel = show(cand, repo)
            break
    pids = {sid(as_dict(p).get("id")) for p in as_list(data.get("participants"))}
    for b in as_list(data.get("blocks")):
        for x in as_list(as_dict(b).get("for")):
            if sid(x) not in pids:
                warn.append(f"блок «{txt(as_dict(b).get('title'))}»: участника «{sid(x)}» нет в participants")
    if m is not None:
        for p in as_list(data.get("participants")):
            ln = sid(as_dict(p).get("lane"))
            if ln and ln not in m.lane:
                warn.append(f"участник «{txt(as_dict(p).get('role'))}»: дорожки «{ln}» нет на карте — на заготовке "
                            "она добавлена снизу")
    return data, m, map_rel, warn


class PrepError(Exception):
    """Подготовка, по которой PDF не собрать: why — что не так с файлом, lines — подробности по местам."""

    def __init__(self, why, lines=()):
        super().__init__("; ".join([why, *lines]))
        self.why, self.lines = why, list(lines)


def default_pdf_path(repo: Path, slug: str, audience: str = "facilitator") -> Path:
    """../local/xpm/ у корня проекта (у родителя репозитория есть local/), иначе out/ скилла (в .gitignore)."""
    name = f"{slug}-prep.pdf" if audience == "facilitator" else f"{slug}-prep-{audience}.pdf"
    local = repo.resolve().parent / "local"
    if local.is_dir():
        return local / "xpm" / name
    return repo / SKILL_OUT / name


def cmd_prep_pdf(arg: str, out: str | None, keep_html: bool, repo: Path, audience: str = "facilitator") -> int:
    path = resolve_prep(arg, repo)
    try:
        prep, m, map_rel, warn = load_prep(path, repo)
    except PrepError as e:
        print(f"PDF не собран: {show(path, repo)} {e.why}{':' if e.lines else ''}")
        for line in e.lines:
            print(f"  {line}")
        return EXIT_FINDINGS
    for w in warn:
        print(f"внимание: {w}", file=sys.stderr)
    slug = sid(prep.get("map")) or path.parent.name
    target = Path(out).resolve() if out else default_pdf_path(repo, slug, audience)
    target.parent.mkdir(parents=True, exist_ok=True)
    doc = render_prep(prep, m, map_rel, audience, material_names(repo))
    chrome = find_chrome()
    if keep_html or not chrome:
        target.with_suffix(".html").write_text(doc, encoding="utf-8")
    if not chrome:
        print("нет Chromium: задайте CHROME или поставьте chromium (chromium-browser, google-chrome) — HTML лежит "
              f"здесь: {target.with_suffix('.html')}", file=sys.stderr)
        return EXIT_USAGE
    with tempfile.TemporaryDirectory(prefix="xpm-prep-") as td:
        src = Path(td) / "prep.html"
        src.write_text(doc, encoding="utf-8")
        tmp_pdf = Path(td) / "prep.pdf"
        cmd = [chrome, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
               "--disable-extensions", "--disable-background-networking", "--disable-sync", "--mute-audio",
               f"--user-data-dir={Path(td) / 'profile'}", "--no-pdf-header-footer", "--print-to-pdf-no-header",
               f"--print-to-pdf={tmp_pdf}", src.as_uri()]
        try:
            res = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=180, check=False)
        except subprocess.TimeoutExpired:
            print(f"Chromium не уложился в 180 с: {chrome}", file=sys.stderr)
            return EXIT_USAGE
        if not tmp_pdf.is_file() or tmp_pdf.stat().st_size < 1000:
            tail = (res.stderr or b"").decode("utf-8", "replace").strip().splitlines()[-3:]
            print(f"Chromium не напечатал PDF ({chrome}, код {res.returncode}): {' / '.join(tail)}", file=sys.stderr)
            return EXIT_USAGE
        shutil.copyfile(tmp_pdf, target)
    print(str(target))
    return EXIT_OK


# ------------------------------------------------------------------ selftest

def selftest() -> int:
    problems = []
    expected = yaml.safe_load((FIXTURES / "expected.yaml").read_text(encoding="utf-8"))

    def compare(label, items, want):
        got = Counter(f.code for f in items)
        want = Counter({k: int(v) for k, v in as_dict(want).items()})
        for code in sorted(set(got) | set(want)):
            if got[code] != want[code]:
                problems.append(f"{label}: {code} — ждём {want[code]}, нашлось {got[code]}")
        for f in items:
            if f.code not in ALL_RULES:
                problems.append(f"{label}: код {f.code} вне реестра RULES и общей проверки")
                continue
            base = ALL_RULES[f.code][0]
            if f.severity not in (base, STABLE_SEVERITY.get(f.code)):
                problems.append(f"{label}: {f.code} с тяжестью {f.severity}, а по таблице — {base}")

    def quiet(fn, *a):
        import contextlib
        import io
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            rc = fn(*a)
        return rc, buf.getvalue()

    with tempfile.TemporaryDirectory(prefix="xpm-selftest-") as td:
        root = Path(td)
        fx = root / DOCS_XPM
        shutil.copytree(FIXTURES, fx, ignore=shutil.ignore_patterns("expected.yaml"))
        for name in as_list(expected.get("build")):
            rc, out = quiet(build_one, fx / name / "map.yaml", root)
            if rc != EXIT_OK:
                problems.append(f"build {name}: код {rc} — {out.strip()}")
        for name, want in as_dict(expected.get("check")).items():
            compare(f"фикстура {name}", check_map(fx / name / "map.yaml", root), want)

        # версия формата не та — находка словами «формат N, нужен M»
        old = as_dict(yaml.safe_load((fx / "broken" / "map.yaml").read_text(encoding="utf-8"))).get("xpm")
        need = f"формат {old}, нужен {schema_at('map', '#/properties/xpm')['const']}"
        if not any(need in f.message for f in check_map(fx / "broken" / "map.yaml", root) if f.code == "XPM-SCHEMA"):
            problems.append(f"фикстура broken: нет находки «{need}» о версии формата")

        # map.md клона после правки map.yaml — F09
        p = fx / "clean-to-be" / "map.yaml"
        d = yaml.safe_load(p.read_text(encoding="utf-8"))
        d["map"]["name"] = d["map"]["name"] + " (правка)"
        p.write_text(yaml.safe_dump(d, allow_unicode=True, sort_keys=False), encoding="utf-8")
        compare("clean-to-be после правки map.yaml", check_map(p, root), {"XPM-F09": 1})

        # файлы общего контекста рядом с картой (канон слоёв методов §4) и решения человека по машинным находкам
        at = "2026-11-29T12:00:00+03:00"

        def ctx_file(folder: Path, kind: str, records: list, name: str = "map"):
            doc = {"context": 1, "map": f"xpm:map:{folder.name}", kind: records}
            (folder / f"{name}.{kind}.yaml").write_text(yaml.safe_dump(doc, allow_unicode=True, sort_keys=False),
                                                        encoding="utf-8")

        def decision(f: Finding, state: str, severity: str, why: str) -> dict:
            """Решение человека по машинной находке — запись файла находок: audit — утилита, lens — check."""
            return {"ref": f.ref, **({"field": f.field} if f.field else {}), "audit": TOOL, "lens": "check",
                    "code": f.code, "severity": severity, "title": short(f.message), "risk": "—", "suggestion": "—",
                    "evidence": f"xpm.py check: {short(f.message, 40)}", "at": at, "state": state,
                    "decided": {"by": "аналитик", "at": at, "why": why}}

        def ctx_only(items):
            return [f for f in items if f.code in CTX_RULES]

        # закрытая карта с зоной, связью-допущением и связью без пояснения — F06 и L03 предупреждениями, L05 ошибкой;
        # решение «принята», записанное по L05 предупреждением, ошибку закрытой карты не снимает — CTX-A02
        seeded = fx / "seeded" / "map.yaml"
        stable = fx / "seeded-stable"
        stable.mkdir()
        d = yaml.safe_load(seeded.read_text(encoding="utf-8"))
        d["map"]["status"] = "stable"
        (stable / "map.yaml").write_text(yaml.safe_dump(d, allow_unicode=True, sort_keys=False), encoding="utf-8")
        found = check_map(stable / "map.yaml", root)
        for code, sev in sorted(STABLE_SEVERITY.items()):
            got = [f for f in found if f.code == code]
            if not got or any(f.severity != sev for f in got):
                problems.append(f"seeded со status: stable — {code} должна быть {sev}")
        l05 = next((f for f in found if f.code == "XPM-L05" and f.ref == "xpm:channel:seeded-stable/phone"), None)
        if l05 is None or l05.field != "refs":
            problems.append("seeded со status: stable — нет XPM-L05 у канала phone с адресом канала и полем refs")
        else:
            ctx_file(stable, "findings", [decision(l05, "принята", "предупреждение", "Связь канала поясним на сессии")])
            items, hidden = check_map_full(stable / "map.yaml", root)
            compare("закрытая карта: решение по XPM-L05", items,
                    Counter(f.code for f in found) + Counter({"CTX-A02": 1}))
            if hidden:
                problems.append(f"закрытая карта: решение у ошибки скрыло находок {hidden}, а не должно ни одной")

        # сборка снимает F09 у посева, остальное на месте
        want = dict(as_dict(as_dict(expected.get("check")).get("seeded")))
        want.pop("XPM-F09", None)
        rc, out = quiet(build_one, seeded, root)
        if rc != EXIT_OK:
            problems.append(f"build seeded: код {rc} — {out.strip()}")
        compare("seeded после build", check_map(seeded, root), want)

        # вид map.md
        md = (fx / "clean" / "map.md").read_text(encoding="utf-8")
        first = md.split("\n", 1)[0]
        if not (first.startswith("<!-- Производный файл") and MD_HASH.search(first) and "не этот файл" in first):
            problems.append("map.md: первая строка — не пометка сборки с хэшем")
        for needle in ("## Паспорт", "## Легенда", "## Дорожки", "## Этапы", "## Ход процесса", "## Барьеры и средства",
                       "## Зоны", "## Связи с другими слоями и методами", "→ ", "⇢ ", "(не обеспечен", "↶ ", "(возврат",
                       "⋮ ", "(взаимодействие", "ключевая точка", "вне контроля", "опциональная", "совместная (+ ",
                       "◇ триггер", "◇ событие", "Таблица решений:", "Таблица решений внутри точки:", "| вердикт |",
                       "**Когда бывает:**", "**Барьеры:**", "**Средства:**", "**Вход:**", "**Выход:**",
                       "**Вход:** выход точки ", " — есть", "(кандидат)", "(есть)", " — вещь",
                       "граница: процесс входит в карту", "| Модальность | как есть |",
                       "| Перспектива | путь героя |", "| актор, человек |", "| агент, машина, внешний |",
                       "| у кого | род | адрес | пояснение | статус |",
                       "| карта | служит | `business:business-problem:", "соответствует `ajtbd:segment:",
                       "| канал | связи | заметка |", "**Связи:**", "раскрывает `ajtbd:job:", "участник «",
                       "источник `business:material:", "_(подтверждено — ", "; слова участника", "| → 4 «Да» |"):
            if needle not in md:
                problems.append(f"map.md чистой фикстуры: нет «{needle}»")

        # индекс карты для общей проверки: адреса частей, поля по схеме, статус закрытия только у карты целиком (status
        # средства и способа снять барьер — пометка метода), подготовка из ветки state, ссылки из refs
        cc = fx / "ctx-clean"             # копия чистой карты: pair и map точки ведут в те же папки рядом
        shutil.copytree(fx / "clean", cc)
        prep = root / STATE_XPM / "ctx-clean" / "prep.yaml"
        prep.parent.mkdir(parents=True)
        prep.write_text((PREP_EXAMPLE / "prep.yaml").read_text(encoding="utf-8")
                        .replace(f"map: {PREP_EXAMPLE.name}\n", "map: ctx-clean\n"), encoding="utf-8")
        idx = Checker(cc / "map.yaml", root).index()
        els = as_dict(idx.get("elements"))
        for ref in ("xpm:map:ctx-clean", "xpm:lane:ctx-clean/buyer", "xpm:stage:ctx-clean/s2",
                    "xpm:channel:ctx-clean/web", "xpm:event:ctx-clean/С1", "xpm:trigger:ctx-clean/Т2",
                    "xpm:point:ctx-clean/3", "xpm:prep:ctx-clean"):
            if ref not in els:
                problems.append(f"index ctx-clean: нет элемента {ref}")
        if idx.get("map") != "xpm:map:ctx-clean" or idx.get("status") != "draft":
            problems.append(f"index ctx-clean: карта {idx.get('map')}, статус {idx.get('status')} — ждём "
                            "xpm:map:ctx-clean и draft")
        if [a for a, e in els.items() if "status" in e] != ["xpm:map:ctx-clean"]:
            problems.append("index ctx-clean: статус закрытия — только у карты целиком, у частей карты его нет")
        if "status" not in as_dict(els.get("xpm:prep:ctx-clean")).get("fields", []):
            problems.append("index ctx-clean: у подготовки нет поля status — ключи корня prep.schema.json")
        if not {"means", "out", "refs"} <= set(as_dict(els.get("xpm:point:ctx-clean/3")).get("fields", [])) or \
                not {"pair", "status", "refs", "links", "legend"} <= set(as_dict(els.get("xpm:map:ctx-clean")).get(
                    "fields", [])):
            problems.append("index ctx-clean: поля точки и карты — не ключи схемы")
        if not {"business:business-problem:dolgiy-vozvrat", "business:stakeholder:nachalnik-sklada"} <= \
                set(idx.get("links", [])):
            problems.append("index ctx-clean: ссылки карты — не значения ref её связей (refs)")

        # ветка комментариев закрытию не мешает, открытая метка не даёт закрыть карту (CTX-K04); элемента нет или поле
        # не по схеме — CTX-R01 и CTX-R02, файл не у карты — CTX-F01
        post = [{"by": "аналитик", "at": at, "text": "Сверить с регламентом склада"}]
        threads = [
            {"id": 1, "ref": "xpm:point:ctx-clean/2", "field": "barriers", "state": "открыт", "posts": post},
            {"id": 2, "ref": "xpm:map:ctx-clean", "field": "purpose", "state": "решён",
             "resolved": {"by": "аналитик", "at": at}, "posts": post},
            {"id": 3, "ref": "xpm:prep:ctx-clean", "field": "participants", "state": "открыт", "posts": post},
            {"id": 4, "ref": "business:business-problem:dolgiy-vozvrat", "state": "открыт", "posts": post}]
        ctx_file(cc, "comments", threads)
        ctx_file(cc, "marks", [
            {"ref": "xpm:point:ctx-clean/3", "field": "out", "kind": "перепроверить",
             "why": "Поменялся вход точки — держит ли его выход", "by": "аналитик", "at": at},
            {"ref": "xpm:lane:ctx-clean/support", "kind": "перепроверить",
             "why": "Поменялся регламент поддержки — та ли это роль", "by": "аналитик", "at": at}])
        compare("общий контекст: ветки и метки у карты в работе", ctx_only(check_map(cc / "map.yaml", root)), {})
        q = cc / "map.yaml"
        d = yaml.safe_load(q.read_text(encoding="utf-8"))
        d["map"]["status"] = "stable"
        q.write_text(yaml.safe_dump(d, allow_unicode=True, sort_keys=False), encoding="utf-8")
        compare("общий контекст: метки у закрытой карты", ctx_only(check_map(q, root)), {"CTX-K04": 2})
        ctx_file(cc, "comments", threads + [
            {"id": 5, "ref": "xpm:point:ctx-clean/99", "state": "открыт", "posts": post},
            {"id": 6, "ref": "xpm:point:ctx-clean/2", "field": "goal", "state": "открыт", "posts": post}])
        ctx_file(cc, "marks", [{"ref": "xpm:point:ctx-clean/2", "kind": "перепроверить", "why": "Метка без карты",
                                "by": "аналитик", "at": at}], name="draft")
        compare("общий контекст: элемента нет, поле не по схеме, файл не у карты", ctx_only(check_map(q, root)),
                {"CTX-K04": 2, "CTX-R01": 1, "CTX-R02": 1, "CTX-F01": 1})

        # решения человека по машинным находкам: «принята» и «ложная» снимают предупреждение и подсказку правила без
        # признака act — у элемента, не у всех находок того же правила; решение на ошибке её не снимает — рядом CTX-A02
        cs = fx / "ctx-seeded"
        shutil.copytree(fx / "seeded", cs)
        before = check_map(cs / "map.yaml", root)
        warn = next((f for f in before if f.code == "XPM-C01" and f.node == "2"), None)
        info = next((f for f in before if f.code == "XPM-F05"), None)
        err = next((f for f in before if f.code == "XPM-S03" and f.node == "Т2"), None)
        places = [(warn, "xpm:point:ctx-seeded/2", "name"), (info, "xpm:point:ctx-seeded/10", None),
                  (err, "xpm:trigger:ctx-seeded/Т2", "table")]
        if any(f is None or (f.ref, f.field) != (ref, field) for f, ref, field in places):
            problems.append("решения: у XPM-C01, XPM-F05 и XPM-S03 посева не те адрес и поле элемента — ждём "
                            + "; ".join(f"{r} · {fl}" for _, r, fl in places))
        else:
            ctx_file(cs, "findings", [
                decision(warn, "принята", "предупреждение", "Так назвал точку владелец"),
                decision(info, "ложная", "подсказка", "Подпись — ожидание согласия, а не условие"),
                decision(err, "принята", "предупреждение", "Строку уберём на сессии")])
            items, hidden = check_map_full(cs / "map.yaml", root)
            want = Counter(f.code for f in before)
            want.subtract({"XPM-C01": 1, "XPM-F05": 1})
            want["CTX-A02"] += 1
            compare("решения по машинным находкам", items, +want)
            if hidden != 2:
                problems.append(f"решения: скрыто находок {hidden}, а ждём 2 — XPM-C01 точки 2 и XPM-F05")
            rc, out = quiet(cmd_check, [cs / "map.yaml"], root, True)
            try:
                rows = json.loads(out)
            except ValueError:
                rows = []
            if rc != EXIT_FINDINGS or not any(r.get("code") == "CTX-A02" and r.get("file") == "map.findings.yaml"
                                              for r in rows) or \
                    any(r.get("code") == "XPM-F05" and r.get("ref") == info.ref for r in rows):
                problems.append(f"check --json с решениями: код {rc}; ждём 1, CTX-A02 из map.findings.yaml и без "
                                "решённой XPM-F05")

            # слияние находок прогона аудита по индексу карты: находка у элемента — в файл, без элемента — в отчёт
            rc, out = quiet(cmd_index, [cs / "map.yaml"], root, True)
            sidx = json.loads(out) if rc == EXIT_OK else {}
            if not {"xpm:zone:ctx-seeded/z1", "xpm:corridor:ctx-seeded/k1"} <= \
                    set(as_dict(as_dict(as_dict(sidx.get("docs/xpm/ctx-seeded")).get("map.yaml")).get("elements"))):
                problems.append("index --json ctx-seeded: ключ не путь от корня docs/xpm/ctx-seeded или нет зоны z1 и "
                                "коридора k1")
            lens = {"lens": "point-cut", "code": "XPM-C04", "severity": "предупреждение",
                    "title": "Два преобразования", "risk": "Выход точки не становится входом следующей",
                    "suggestion": "Разделить точку — /xpm-deep-dive", "evidence": "map.yaml: точка 4",
                    "audit": "xpm-audit", "at": at}
            try:
                res = ctx.merge_file(cs / "map.findings.yaml",
                                     [{**lens, "ref": "xpm:point:ctx-seeded/4", "field": "out"},
                                      {**lens, "ref": "xpm:point:ctx-seeded/99"}],
                                     {"audit": "xpm-audit", "lenses": ["point-cut"]}, index=sidx, write=True,
                                     repo=root)
                if len(res.added) != 1 or len(res.report) != 1:
                    problems.append(f"слияние по индексу карты: добавлено {len(res.added)}, в отчёт "
                                    f"{len(res.report)} — ждём 1 и 1")
                compare("check после слияния прогона", ctx_only(check_map(cs / "map.yaml", root)), {"CTX-A02": 1})
            except ctx.MergeError as e:
                problems.append(f"слияние по индексу карты: {e}")

        # признак act: решение «принята» у правила, которое решением не закрывают, не действует — находка на месте,
        # рядом CTX-A02 о ней; решение у правила без act у того же элемента находку снимает
        ca = fx / "ctx-act"
        shutil.copytree(fx / "seeded", ca)
        before = check_map(ca / "map.yaml", root)
        acted = next((f for f in before if f.code == "XPM-C06" and f.node == "2"), None)
        judged = next((f for f in before if f.code == "XPM-C01" and f.node == "2"), None)
        if acted is None or judged is None or not RULES["XPM-C06"].act or RULES["XPM-C01"].act:
            problems.append("признак act: в посеве нет XPM-C06 и XPM-C01 у точки 2, или act не у XPM-C06, а у XPM-C01")
        else:
            ctx_file(ca, "findings", [decision(acted, "принята", "предупреждение", "Средство найдём на сессии"),
                                      decision(judged, "принята", "предупреждение", "Так назвал точку владелец")])
            items, hidden = check_map_full(ca / "map.yaml", root)
            want = Counter(f.code for f in before)
            want.subtract({"XPM-C01": 1})
            want["CTX-A02"] += 1
            compare("признак act: решения у правила с act и без него", items, +want)
            kept = {(f.code, f.ref, f.field) for f in items}
            told = [f for f in items if f.code == "CTX-A02" and f.file == "map.findings.yaml"
                    and f.item == f"находка XPM-C06 · {acted.ref} · {acted.field}"]
            if hidden != 1 or (acted.code, acted.ref, acted.field) not in kept or len(told) != 1:
                problems.append(f"признак act: скрыто находок {hidden}, а ждём 1 — XPM-C01 точки 2; XPM-C06 точки 2 "
                                "остаётся, рядом одна CTX-A02 о ней")

        # реестр правил: свои коды и коды общей проверки; признак act в таблице, в --json и в реестре один, у ошибок
        # его нет — ошибку решением и так не снимают
        rc, out = quiet(cmd_rules, False)
        if rc != EXIT_OK or any(f"| {k} |" not in out for k in ALL_RULES):
            problems.append("rules: в таблице не все коды XPM-… и CTX-…")
        cells = {line.split("|")[1].strip(): line.split("|")[2] for line in out.splitlines() if line.startswith("| ")}
        listed = {r.get("code"): r.get("act") for r in json.loads(quiet(cmd_rules, True)[1])}
        odd = sorted(k for k, r in ALL_RULES.items()
                     if listed.get(k) is not r.act or (NO_DECISION in cells.get(k, "")) is not r.act)
        if odd:
            problems.append(f"rules: признак act в таблице, в --json и в реестре расходится — {', '.join(odd)}")
        odd = sorted(k for k, r in RULES.items() if r.act and r.severity == "error")
        if odd:
            problems.append(f"признак act у ошибок лишний: ошибку решением и так не снимают — {', '.join(odd)}")

        # new: slug, коллизия, форма
        repo2 = root / "repo"
        (repo2 / DOCS_XPM).mkdir(parents=True)
        for k in (1, 2):
            rc, out = quiet(cmd_new, "Запись к врачу", "как будет", "Пациент", repo2)
            slug = "zapis-k-vrachu" + ("" if k == 1 else "-2")
            if f"завожу как `{slug}`" not in out or not (repo2 / DOCS_XPM / slug / "map.yaml").is_file():
                problems.append(f"new: ждём «завожу как `{slug}`» и файл — вывод: {out.strip()}")
        newmap = repo2 / DOCS_XPM / "zapis-k-vrachu" / "map.yaml"
        if newmap.is_file():
            compare("новая карта", check_map(newmap, repo2), expected.get("new"))
        # index --json: ключ — путь папки карты от корня репозитория; карта, которая не читается или не проходит
        # схему, — пустой индекс, причина в stderr, код 1: по неполному индексу слияние убрало бы решения
        import contextlib
        import io
        if newmap.is_file():
            rc, out = quiet(cmd_index, [newmap], repo2, True)
            if rc != EXIT_OK or list(json.loads(out)) != ["docs/xpm/zapis-k-vrachu"]:
                problems.append(f"index --json: код {rc}, ключи {out.strip()[:120]} — ждём 0 и docs/xpm/zapis-k-vrachu")
        for n, text in enumerate(("xpm: 4\nmap: [\n", "- 1\n", "xpm: 4\nmap: {name: 1}\n")):
            bad = repo2 / DOCS_XPM / f"broken-{n}" / "map.yaml"
            bad.parent.mkdir(parents=True)
            bad.write_text(text, encoding="utf-8")
            err = io.StringIO()
            with contextlib.redirect_stderr(err):
                rc, out = quiet(cmd_index, [bad], repo2, True)
            if rc != EXIT_FINDINGS or json.loads(out) != {f"docs/xpm/broken-{n}": {}} or \
                    "адресов нет" not in err.getvalue():
                problems.append(f"index --json карты, которая не читается или не проходит схему ({text!r}): код "
                                f"{rc}, вывод {out.strip()[:80]} — ждём 1, пустой индекс и причину в stderr")
        # строгое чтение (README method-context, «Строгое чтение своих файлов»): карта с повтором ключа или битым
        # синтаксисом — одна XPM-SCHEMA, хотя рядом файлы общего контекста: правила карты молчат, CTX-F04 её не
        # повторяет; индекс пуст, build не трогает map.md. Сначала целая карта: ошибка не оттого, что папка пуста
        cr = fx / "ctx-read"
        shutil.copytree(fx / "clean", cr)
        ctx_file(cr, "comments", [{"id": 1, "ref": "xpm:point:ctx-read/2", "state": "открыт", "posts": post}])
        ctx_file(cr, "marks", [{"ref": "xpm:point:ctx-read/99", "kind": "перепроверить", "why": "Точки нет",
                                "by": "аналитик", "at": at}])
        rm = cr / "map.yaml"
        whole, md_before = rm.read_text(encoding="utf-8"), (cr / "map.md").read_text(encoding="utf-8")
        compare("строгое чтение, целая карта", check_map(rm, root),
                {**as_dict(as_dict(expected.get("check")).get("clean")), "CTX-R01": 1})
        for label, tail, words in (("повтор ключа", "\nmap: {name: Другая}\n", "ключ «map» повторяется"),
                                   ("битый синтаксис", "\nx: [1\n", "исправьте синтаксис")):
            rm.write_text(whole + tail, encoding="utf-8")
            items = check_map(rm, root)
            compare(f"строгое чтение, {label}", items, {"XPM-SCHEMA": 1})
            if not any(words in f.message for f in items):
                problems.append(f"строгое чтение, {label}: в XPM-SCHEMA нет «{words}»")
            rc, out = quiet(build_one, rm, root)
            if rc != EXIT_FINDINGS or words not in out or (cr / "map.md").read_text(encoding="utf-8") != md_before:
                problems.append(f"строгое чтение, {label}: build — код {rc}, вывод {out.strip()[:120]}; ждём 1, "
                                f"«{words}» и прежний map.md")
            err = io.StringIO()
            with contextlib.redirect_stderr(err):
                rc, out = quiet(cmd_index, [rm], root, True)
            if rc != EXIT_FINDINGS or json.loads(out) != {"docs/xpm/ctx-read": {}} or words not in err.getvalue():
                problems.append(f"строгое чтение, {label}: index — код {rc}, вывод {out.strip()[:80]}; ждём 1, пустой "
                                f"индекс и «{words}» в stderr")

        # подготовка не прочитана — prep-pdf отказывает; не прочитана карта — заготовка без узлов с предупреждением
        pr = root / "prep-read" / "prep.yaml"
        pr.parent.mkdir()
        ready = (PREP_EXAMPLE / "prep.yaml").read_text(encoding="utf-8")
        pr.write_text(ready + "\ntitle: Другой заголовок\n", encoding="utf-8")
        rc, out = quiet(cmd_prep_pdf, str(pr), str(pr.with_suffix(".pdf")), False, root)
        if rc != EXIT_FINDINGS or "PDF не собран" not in out or "ключ «title» повторяется" not in out or \
                pr.with_suffix(".pdf").exists():
            problems.append(f"строгое чтение, повтор ключа в подготовке: prep-pdf — код {rc}, вывод "
                            f"{out.strip()[:160]}; ждём 1, «PDF не собран», сам ключ и никакого файла")
        pr.write_text(ready, encoding="utf-8")
        pr.with_name("map.yaml").write_text("xpm: 4\nmap: {}\nmap: {}\n", encoding="utf-8")
        try:
            _, pm, _, warn = load_prep(pr, root)
            if pm is not None or not any("заготовка без узлов" in w and "повторяется" in w for w in warn):
                problems.append(f"строгое чтение, повтор ключа в карте подготовки: модель {pm}, предупреждения {warn}; "
                                "ждём заготовку без узлов")
        except PrepError as e:
            problems.append(f"строгое чтение, повтор ключа в карте подготовки: {e}; ждём только предупреждение")

        # статус подготовки (канон слоёв методов §4): check проверяет подготовку вместе с картой — PREP-SCHEMA у
        # xpm:prep:<карта>. Черновику без статуса или со статусом «собирается» участники и вопросы не нужны, а PDF без
        # них не собирается при любом статусе
        cs = fx / "prep-status"
        shutil.copytree(fx / "clean", cs)
        ps = root / STATE_XPM / "prep-status" / "prep.yaml"
        ps.parent.mkdir(parents=True)
        full = yaml.safe_load(ready)
        full["map"] = "prep-status"
        full.pop("status", None)
        bare = {k: v for k, v in full.items() if k not in ("participants", "blocks")}
        when = "2026-11-29T14:05:00+03:00"

        def put_prep(doc):
            ps.write_text(yaml.safe_dump(doc, allow_unicode=True, sort_keys=False), encoding="utf-8")

        def prep_items():
            return [f for f in check_map(cs / "map.yaml", root) if f.code == "PREP-SCHEMA"]

        for label, doc in (("без статуса", full), ("собирается", {**full, "status": {"state": "собирается"}}),
                           ("готова", {**full, "status": {"state": "готова", "at": when}}),
                           ("проведена", {**full, "status": {"state": "проведена", "at": when}}),
                           ("черновик без статуса", bare),
                           ("черновик «собирается»", {**bare, "status": {"state": "собирается"}})):
            put_prep(doc)
            items = prep_items()
            if items:
                problems.append(f"статус подготовки, {label}: ждём без находок, а вышло {items[0].message}")
        for label, doc, field, words in (
                ("готова без at", {**full, "status": {"state": "готова"}}, "status", "нет времени (at)"),
                ("собирается с at", {**full, "status": {"state": "собирается", "at": when}}, "status",
                 "времени (at) не бывает"),
                ("готова без участников", {**full, "participants": [], "status": {"state": "готова", "at": when}},
                 "participants", "кого звать, не видно"),
                ("проведена без вопросов", {**{k: v for k, v in full.items() if k != "blocks"},
                                            "status": {"state": "проведена", "at": when}}, "blocks",
                 "о чём спрашивали, не видно"),
                ("не то слово", {**full, "status": {"state": "готово"}}, "status", "не из списка"),
                ("только дата", {**full, "status": {"state": "готова", "at": "2026-11-29"}}, "status",
                 "с часовым поясом"),
                ("тридцатое февраля", {**full, "status": {"state": "готова", "at": "-".join(("2026", "02", "30")) +
                                                          "T10:00:00+03:00"}}, "status", "такой даты"),
                ("чужая карта", {**full, "map": "drugaya"}, "map", "лежит у карты «prep-status»")):
            put_prep(doc)
            items = prep_items()
            got = [(f.ref, f.field, f.file, f.severity) for f in items]
            if got != [("xpm:prep:prep-status", field, "prep.yaml", "error")] or words not in items[0].message:
                problems.append(f"статус подготовки, {label}: ждём одну ошибку поля {field} со словами «{words}», "
                                f"а вышло {[(f.field, f.message) for f in items]}")

        # ошибка подготовки карте не мешает, ошибка карты — подготовке: каждая одна
        ps.write_text(ready.replace(f"map: {PREP_EXAMPLE.name}\n", "map: prep-status\n") + "\ntitle: Другой\n",
                      encoding="utf-8")
        whole = Counter(f.code for f in check_map(cs / "map.yaml", root))
        if whole != Counter({**as_dict(as_dict(expected.get("check")).get("clean")), "PREP-SCHEMA": 1}):
            problems.append(f"подготовка с повтором ключа: находки {dict(whole)} — ждём её PREP-SCHEMA и находки чистой "
                            "карты")
        (cs / "map.yaml").write_text((cs / "map.yaml").read_text(encoding="utf-8") + "\nmap: {}\n", encoding="utf-8")
        compare("подготовка и карта с повтором ключа", check_map(cs / "map.yaml", root),
                {"XPM-SCHEMA": 1, "PREP-SCHEMA": 1})

        for label, doc, keys in (("без участников и вопросов", bare, ("participants", "blocks")),
                                 ("«собирается» без вопросов",
                                  {**full, "blocks": [], "status": {"state": "собирается"}}, ("blocks",))):
            put_prep(doc)
            rc, out = quiet(cmd_prep_pdf, str(ps), str(ps.with_suffix(".pdf")), False, root)
            told = [k for k in ("participants", "blocks") if f"{k}: нет " in out]
            if rc != EXIT_FINDINGS or told != list(keys) or ps.with_suffix(".pdf").exists():
                problems.append(f"PDF подготовки {label}: код {rc}, вывод {out.strip()[:200]}; ждём 1, «{keys}» и "
                                "никакого файла")

        # слова о нехватке — к тем же ключам и статусам, что в схеме; образец времени — как у файлов общего контекста
        cond = validator("prep").schema
        states = as_dict(as_dict(as_dict(cond.get("if")).get("properties")).get("status"))
        states = as_dict(as_dict(states.get("properties")).get("state")).get("enum")
        if list(READY_PART) != as_dict(cond.get("then")).get("required") or list(READY_WHY) != states or \
                any(list(unseen) != states for _, _, unseen in READY_PART.values()):
            problems.append("условие статуса: ключи и статусы READY_PART и READY_WHY расходятся с prep.schema.json")
        shared = json.loads((Path(ctx.__file__).resolve().parent.parent / "schemas" / "context.schema.json")
                            .read_text(encoding="utf-8"))
        if schema_at("prep", "#/$defs/at").get("pattern") != as_dict(as_dict(shared.get("$defs")).get("at")).get(
                "pattern"):
            problems.append("prep.schema.json: образец at не такой, как у файлов общего контекста")

        # вид карты (map.view.yaml): верный вид у копии чистой карты — ни одной находки; повтор ключа — одна
        # VIEW-SCHEMA, закрепления не сверяются; вид чужой карты; ошибка карты виду не мешает, а закрепления без карты
        # не сверяются
        if schema_at("view", "#/$defs/at").get("pattern") != as_dict(as_dict(shared.get("$defs")).get("at")).get(
                "pattern"):
            problems.append("view.schema.json: образец at не такой, как у файлов общего контекста")
        cv = fx / "view-clean"
        shutil.copytree(fx / "clean", cv)
        signed = {"why": "Подпись ветки легла на имя точки", "by": "агент", "at": at}
        view = {"xpm-view": 1, "map": "xpm:map:view-clean", "pins": [
            {"ref": "xpm:point:view-clean/1", "set": {"col": 1, "row": "main", "gap": 2.5}, **signed},
            {"ref": "xpm:trigger:view-clean/Т1", "set": {"gap": 3}, **signed},
            {"ref": "xpm:link:view-clean/Т1>7",
             "set": {"out": "низ", "in": "лево", "label": {"overview": "начало", "details": "начало"}}, **signed},
            {"ref": "xpm:link:view-clean/7>3", "set": {"out": "низ", "in": "верх"}, **signed},
            {"ref": "xpm:link:view-clean/4>5", "set": {"via": [{"col": 4.5, "lane": "courier"}],
                                                       "label": {"overview": "скрыть"}}, **signed},
            {"ref": "xpm:link:view-clean/Т2>3", "set": {"over": True}, **signed}]}
        vp = cv / "map.view.yaml"
        good = yaml.safe_dump(view, allow_unicode=True, sort_keys=False)
        vp.write_text(good, encoding="utf-8")
        compare("верный вид у чистой карты", check_map(cv / "map.yaml", root),
                as_dict(expected.get("check")).get("clean"))
        for label, text, words in (("вид с повтором ключа", good + "map: xpm:map:view-clean\n", "повторяется"),
                                   ("вид чужой карты", good.replace("map: xpm:map:view-clean", "map: xpm:map:clinic"),
                                    "лежит у карты «xpm:map:view-clean»")):
            vp.write_text(text, encoding="utf-8")
            items = check_map(cv / "map.yaml", root)
            if [(f.code, f.file) for f in items] != [("VIEW-SCHEMA", "map.view.yaml")] or words not in items[0].message:
                problems.append(f"{label}: ждём одну VIEW-SCHEMA со словами «{words}», а вышло "
                                f"{[(f.code, f.message) for f in items]}")
        vp.write_text(good, encoding="utf-8")
        (cv / "map.yaml").write_text((cv / "map.yaml").read_text(encoding="utf-8") + "\nmap: {}\n", encoding="utf-8")
        compare("верный вид у карты с повтором ключа", check_map(cv / "map.yaml", root), {"XPM-SCHEMA": 1})

        # подпись строки таблицы решений триггера — подпись её ветки; у строки точки подписи не бывает
        tm = Model({"nodes": [{"id": "Т", "type": "trigger", "table": {"columns": ["Сумма"], "rows": [
            {"cells": ["до 10 000"], "to": "1", "label": "сразу"}, {"cells": ["больше"], "to": "2"}]}}]})
        if [(x.dst, x.label) for x in tm.out.get("Т", [])] != [("1", "сразу"), ("2", "больше")]:
            problems.append("подпись строки таблицы триггера: ветка без подписи строки — ждём её подписью ветки, "
                            "без неё — ячейки строки")
        if not any("не бывает to и label" in f.message for f in check_map(fx / "broken" / "map.yaml", root)
                   if f.code == "XPM-SCHEMA"):
            problems.append("фикстура broken: нет находки схемы о to и label у строки таблицы точки")

        # что вернёт load_yaml: << читается, остальное — причина словами и как исправить
        q = root / "load.yaml"
        q.write_text("x: &x {k: 1}\ny: {<<: *x, n: 2}\n", encoding="utf-8")
        if load_yaml(q) != ({"x": {"k": 1}, "y": {"k": 1, "n": 2}}, None):
            problems.append(f"load_yaml, «<<»: {load_yaml(q)} — ждём обычное чтение")
        for text, words in (("map: {\n", "исправьте синтаксис"),
                            ("at: " + "-".join(("2026", "13", "45")), "возьмите значение в кавычки"),
                            ("a: !!bool abc\n", "исправьте значение"), ("a: " + "[" * 3000, "исправьте значение"),
                            ("a: &a [*a]\n", "цикл псевдонимов"), ("a: {b: 1, b: 2}\n", "ключ «b» повторяется"),
                            ("".join(f"k{n}: 1\nk{n}: 2\n" for n in range(7)), "и ещё таких мест: 2")):
            q.write_text(text, encoding="utf-8")
            data, why = load_yaml(q)
            if data is not None or words not in (why or ""):
                problems.append(f"load_yaml, «{short(text, 20)}»: ждём «{words}», а вышло «{short(why, 200)}»")
        if slugify("Ёлка: щука и съезд!") != "elka-shchuka-i-sezd":
            problems.append(f"slugify: «Ёлка: щука и съезд!» → {slugify('Ёлка: щука и съезд!')}")

    # списки значений утилиты — те же, что в схемах, и в том же порядке
    for kind, pointer, values in ENUMS:
        try:
            got = tuple(as_dict(schema_at(kind, pointer)).get("enum", ()))
        except (KeyError, IndexError, TypeError, ValueError):
            got = None
        if got != values:
            problems.append(f"схема {kind}, {pointer}: в схеме {got}, у утилиты {values}")

    # пример
    for name, want in as_dict(expected.get("example")).items():
        path = EXAMPLES / name / "map.yaml"
        if not path.is_file():
            problems.append(f"пример {name}: нет {show(path)}")
            continue
        compare(f"пример {name}", check_map(path, REPO), want)
        prep_path = EXAMPLES / name / "prep.yaml"
        if prep_path.is_file():
            try:
                prep, m, map_rel, warn = load_prep(prep_path, REPO)
                docs = {"facilitator": render_prep(prep, m, map_rel), "participants":
                        render_prep(prep, m, map_rel, "participants")}
                want_in = {"facilitator": ("Заготовка карты", "Участники", "План по минутам", "Луковица",
                                           "Вопросы по участкам процесса", "Гипотезы к проверке",
                                           "Что попросить заранее", "Памятка ведущему", "Ведущий участник",
                                           "Чей опыт подробно", "Глубина", "<svg"),
                           "participants": ("Зачем встречаемся", "Кто участвует", "План встречи",
                                            "Что подготовить и принести", "Как пройдёт разговор")}
                want_out = {"facilitator": ("{{",),
                            "participants": ("{{", "Гипотезы", "Памятка", "Луковица", "Что знаем о бизнесе",
                                             "Вопросы по участкам", "что спросить", "куда копать", "Заготовка карты")}
                for aud, doc in docs.items():
                    plain = doc.replace("­", "")
                    for needle in want_in[aud]:
                        if needle not in plain:
                            problems.append(f"HTML {aud} примера {name}: нет «{needle}»")
                    for needle in want_out[aud]:
                        if needle in plain:
                            problems.append(f"HTML {aud} примера {name}: лишнее «{needle}»")
                for w in warn:
                    problems.append(f"подготовка {name}: {w}")
            except PrepError as e:
                problems.append(f"prep.yaml примера {name}: {e}")

    if problems:
        print(f"расхождений: {len(problems)}")
        for line in problems:
            print(f"  {line}")
        return EXIT_FINDINGS
    print("ок")
    return EXIT_OK


# ------------------------------------------------------------------ CLI

def resolve_maps(args: list[str], repo: Path) -> list[Path]:
    if not args:
        base = repo / DOCS_XPM
        return sorted(p.resolve() for p in base.glob("*/map.yaml") if p.is_file()) if base.is_dir() else []
    out = []
    for a in args:
        found = None
        for c in (Path(a), repo / a):
            if c.is_file():
                found = c.resolve()
                break
            if c.is_dir() and (c / "map.yaml").is_file():
                found = (c / "map.yaml").resolve()
                break
        if found is None and SLUG.match(a) and (repo / DOCS_XPM / a / "map.yaml").is_file():
            found = (repo / DOCS_XPM / a / "map.yaml").resolve()
        if found is None:
            raise UsageError(f"карта «{a}» не найдена: нет файла, папки с map.yaml и "
                             f"{show(repo / DOCS_XPM / a / 'map.yaml', repo)}")
        out.append(found)
    return out


def parser() -> argparse.ArgumentParser:
    ap = argparse.ArgumentParser(prog="xpm.py", description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--selftest", action="store_true",
                    help="самопроверка на фикстурах, файлах общего контекста и примере (то же — selftest)")
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--repo", metavar="PATH", help="корень репозитория стратегии (по умолчанию — тот, где лежит скилл)")
    sub = ap.add_subparsers(dest="cmd", metavar="команда")
    p = sub.add_parser("check", parents=[common], help="схема, машинные правила карты и файлы общего контекста рядом")
    p.add_argument("maps", nargs="*", metavar="MAP")
    p.add_argument("--json", action="store_true", help="находки списком JSON: map, code, severity, message, node, "
                                                       "link, ref, field, file, item")
    p = sub.add_parser("build", parents=[common], help="собрать map.md из map.yaml")
    p.add_argument("maps", nargs="*", metavar="MAP")
    p = sub.add_parser("new", parents=[common], help="добавить docs/xpm/<slug>/map.yaml")
    p.add_argument("name", metavar="NAME", help="название процесса словами")
    p.add_argument("--modality", choices=MODALITY, default="как есть",
                   help="модальность карты: «как есть» (по умолчанию), «как будет» или «гибрид»")
    p.add_argument("--actor", default="Потребитель", help="роль дорожки-актора (по умолчанию «Потребитель»)")
    p = sub.add_parser("prep-pdf", parents=[common], help="PDF подготовки к сессии из prep.yaml")
    p.add_argument("map", metavar="MAP")
    p.add_argument("--for", dest="audience", choices=AUDIENCES, default="facilitator",
                   help="кому документ: ведущему (по умолчанию, всё и заготовка карты) или участникам встречи "
                        "(рассылают заранее: когда, зачем, кто участвует, план, что принести, как пройдёт разговор)")
    p.add_argument("--out", metavar="PATH", help="куда положить PDF")
    p.add_argument("--html", action="store_true", help="сохранить рядом с PDF и HTML, из которого он напечатан")
    p = sub.add_parser("index", parents=[common], help="адреса элементов карты для общего контекста приложения")
    p.add_argument("maps", nargs="*", metavar="MAP")
    p.add_argument("--json", action="store_true", help="индекс JSON {<путь папки карты от корня репозитория>: {<файл "
                                                       "карты>: {map, status, elements, links}}}; индекс одной карты "
                                                       "берут context.py check --index и merge --index; карта не "
                                                       "читается или не проходит схему — индекс пуст, код 1")
    p = sub.add_parser("rules", help="реестр машинных правил вместе с правилами CTX-… общей проверки")
    p.add_argument("--json", action="store_true", help="реестр списком JSON: code, severity, stable_severity, act "
                                                       "(true — решением не закрывают), rule")
    sub.add_parser("selftest", help="самопроверка на фикстурах, файлах общего контекста и примере")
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
        repo = Path(a.repo).resolve() if getattr(a, "repo", None) else REPO
        if not repo.is_dir():
            raise UsageError(f"--repo {a.repo}: папки нет")
        if a.cmd == "check":
            return cmd_check(resolve_maps(a.maps, repo), repo, a.json)
        if a.cmd == "build":
            return cmd_build(resolve_maps(a.maps, repo), repo)
        if a.cmd == "new":
            return cmd_new(a.name, a.modality, a.actor, repo)
        if a.cmd == "prep-pdf":
            return cmd_prep_pdf(a.map, a.out, a.html, repo, a.audience)
        if a.cmd == "index":
            return cmd_index(resolve_maps(a.maps, repo), repo, a.json)
        if a.cmd == "rules":
            return cmd_rules(a.json)
        if a.cmd == "selftest":
            return selftest()
    except UsageError as e:
        print(f"xpm.py: {e}", file=sys.stderr)
        return EXIT_USAGE
    return EXIT_USAGE


if __name__ == "__main__":
    sys.exit(main())
