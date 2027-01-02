# Décisions d'architecture

Une page par choix : le contexte, la décision, ses effets et ce qui a été écarté.

| ADR | Décision |
| --- | --- |
| [001](ADR-001-un-seul-binaire.md) | Un seul binaire Go, interface web comprise |
| [002](ADR-002-postgresql-partage.md) | PostgreSQL partagé, avec des rôles séparés |
| [003](ADR-003-vie-privee-deux-fois.md) | Vie privée contrôlée deux fois ; interdit vaut inexistant |
| [004](ADR-004-virements.md) | Chaque côté d'un virement est équilibré seul |
| [005](ADR-005-montants-exacts.md) | Montants exacts, aucune conversion cachée |
| [006](ADR-006-cles-d-acces.md) | Clés d'accès sans mot de passe, codes de secours |
| [007](ADR-007-aucun-tiers-dans-l-interface.md) | Aucune ressource d'un autre site, politique CSP stricte |
| [008](ADR-008-application-web-installable.md) | Application web installable plutôt que les magasins |
| [009](ADR-009-lignes-bancaires.md) | Les lignes de la banque sont des preuves, reliées aux opérations |
| [010](ADR-010-releves-verrouilles.md) | Un relevé validé verrouille |
| [011](ADR-011-lecture-des-fichiers.md) | La lecture des fichiers bancaires est dans Talent (remplacée par [037](ADR-037-lecture-partagee.md)) |
| [012](ADR-012-noms-connus.md) | Noms connus communs à la famille (remplacée par [035](ADR-035-noms-appris.md)) |
| [013](ADR-013-listes-en-fichiers.md) | Catégories et listes dans des fichiers |
| [014](ADR-014-logos.md) | Logos pris sur le site même, sans service tiers |
| [015](ADR-015-copie-hors-ligne.md) | Hors ligne : une copie entière, pas un flux de changements |
| [016](ADR-016-migrations.md) | Une migration appliquée ne change plus |
| [017](ADR-017-bibliotheques-de-securite.md) | Des bibliothèques pour la sécurité |
| [018](ADR-018-factures-qr.md) | Les factures QR se lisent sur l'appareil |
| [019](ADR-019-cours.md) | Les cours viennent de Yahoo Finance |
| [020](ADR-020-categories-par-ia.md) | Une IA peut proposer des catégories, sur des noms seulement |
| [021](ADR-021-assistant-personnel.md) | Un assistant personnel lit, avec les droits de la personne |
| [022](ADR-022-prevoyance.md) | La prévoyance est une marque sur le compte, hors du total |
| [023](ADR-023-remboursements-attendus.md) | Une attente n'est pas une créance, et n'est pas une opération |
| [024](ADR-024-dossier-impots.md) | Le dossier impôts donne des chiffres sous les codes vaudois, et ne calcule pas l'impôt |
| [025](ADR-025-paiements-reguliers.md) | Les paiements réguliers sont trouvés dans l'historique, par une règle simple |
| [026](ADR-026-reste-a-vivre.md) | Le reste à vivre va jusqu'au prochain revenu, et dit ce qu'il a retiré |
| [027](ADR-027-ranger-par-metier.md) | Les écrans sont rangés par métier, d'après un seul plan |
| [028](ADR-028-quatre-langues.md) | Quatre langues, chacune chargée à la demande |
| [029](ADR-029-projets.md) | Un projet appartient à la famille et sort ses opérations des budgets |
| [030](ADR-030-alias.md) | Un alias groupe des tiers par le début de leur nom, sans rien écrire sur eux |
| [031](ADR-031-grand-livre-en-packages.md) | Le grand livre est découpé en packages à couches |
| [032](ADR-032-virements-par-instant.md) | Les comptes Revolut se relient par l'instant |
| [033](ADR-033-reconciliateur.md) | Les virements se relient aussi après coup, sur proposition |
| [034](ADR-034-une-seule-monnaie.md) | « Ma situation » peut se lire dans une seule monnaie |
| [035](ADR-035-noms-appris.md) | Les noms connus s'apprennent des classements faits à la main |
| [036](ADR-036-demonstration.md) | La démonstration vit à côté des vraies familles, et repart de zéro chaque nuit |
| [037](ADR-037-lecture-partagee.md) | La lecture des fichiers bancaires est une bibliothèque partagée avec camt-csv |
| [038](ADR-038-classement-partage.md) | Le classement par les noms vient de la bibliothèque partagée avec camt-csv |
| [039](ADR-039-classeurs-excel.md) | Les classeurs Excel de deux banques : le format vient de la lecture |
| [040](ADR-040-releves-pdf.md) | Les relevés en PDF : où en est la lecture, et ce qui se compare |
