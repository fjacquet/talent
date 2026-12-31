# Règles internes

Ces pages disent comment Talent tient ses règles, pour qui lit ou change le code. Le [mode d'emploi](../utiliser.md) dit comment s'en servir, les [décisions d'architecture](../adr/index.md) disent pourquoi.

| Page | Sujet |
| --- | --- |
| [Grand livre](grand-livre.md) | Opérations, lignes, virements, dates, soldes, sommes |
| [États et verrous](transitions.md) | États d'une opération, champs modifiables, relevés, annulation, historique |
| [Lignes bancaires](allocations.md) | Empreintes, décisions d'un import, liaisons |
| [Droits et isolation](droits.md) | Niveaux d'accès, rôles et règles PostgreSQL, tests |

En cas d'écart, les migrations (`migrations/`) et les tests font foi : corrigez alors la page.
