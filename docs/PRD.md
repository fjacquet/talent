# Talent : ce que le produit doit faire

## Le problème

Une famille a des comptes en plusieurs devises, des dépenses communes et des comptes personnels. Les
outils de budget convertissent sans le dire, demandent les identifiants bancaires, ou montrent tout à tout
le monde.

Talent est un budget familial qu'on installe sur son propre serveur et qu'on utilise dans un navigateur.
Il lit et organise. Il ne fait aucun paiement et ne demande jamais d'identifiants bancaires.

## Les utilisateurs

- **Les membres d'une famille** : saisir vite, importer les relevés, comprendre les dépenses, garder
  certains comptes pour soi.
- **La personne qui héberge** : installer, inviter, sauvegarder et restaurer sans y passer ses soirées.
  Elle peut aussi inviter d'autres familles, chacune isolée des autres.

## Buts

- Des soldes justes au centime, et un écart toujours montré.
- Saisir une dépense en quelques secondes.
- La vie privée entre membres d'une famille.
- Reprendre son historique, et pouvoir ressortir ses données.

## Hors du produit

Paiements et virements réels, connexion directe aux banques, fiscalité (sauf les chiffres à reporter), comptabilité d'entreprise,
inscription publique.

## Principes

1. Un montant ne change jamais de devise.
2. Le relevé de la banque fait foi.
3. Privé par défaut.
4. Rien n'est écrit sans être montré : aperçu avant import, confirmation avant de défaire.
5. Aucune ressource d'un autre site.

## Exigences et état

« Fait » veut dire présent dans le code et à l'écran. État à la version 0.28.

| Étape | Exigence | État |
| --- | --- | --- |
| Fondations | Serveur unique, base PostgreSQL, application installable | Fait |
| | Déploiement et sauvegarde chiffrée toutes les heures | Fait |
| Comptes | Inscription sur invitation, clés d'accès, codes de secours, appareils connectés | Fait |
| | Comptes en plusieurs devises, groupes, clôture, logos | Fait |
| | Dépenses, revenus, répartition, remboursements, opérations prévues | Fait |
| | Virements et changes, historique, « Défaire », conflits entre deux saisies | Fait |
| Imports | camt.053, Revolut, Viseca, CSV de camt-csv, autres CSV, Excel de Crédit Agricole et de Lendosphere, avec aperçu et annulation | Fait |
| | Catégories, noms connus, import et export de ces listes | Fait |
| | Contrôle avec la banque et verrouillage | Fait |
| | Relier ou détacher à la main des lignes de banque, fusionner des tiers | Fait |
| | Relier après coup deux opérations en un virement ([guide](importer.md#relier-les-virements), [décision](adr/ADR-033-reconciliateur.md)) | Fait |
| Historique | Rapports de dépenses, de revenus et de patrimoine ; recherche | Fait |
| | Export de toutes les données, relu par l'exploitant | Fait |
| | Courbes des soldes, du patrimoine, des cours, des catégories, des budgets, des objectifs et de la prévision, dont chaque point se lit | Fait |
| | Sankey des revenus et des dépenses | Fait |
| | Reprise d'un historique complet (essai sur un vrai export d'iCompta à faire) | Fait |
| | Dossier impôts : les chiffres d'une année sous les codes de la déclaration vaudoise, imprimable et en CSV ([guide](impots.md)) | Fait |
| Comprendre | Reste à vivre jusqu'au prochain revenu, avec son calcul ; taux d'épargne | Fait |
| | Paiements réguliers trouvés dans l'historique, proposés comme échéances | Fait |
| | Doublon ou montant inhabituel signalé à la saisie, sans rien bloquer | Fait |
| | « Et si » dans la prévision ; bilan annuel imprimable | Fait |
| Suisse | Comptes de prévoyance (2e pilier, 3a) marqués et hors du total, versements 3a de l'année | Fait |
| | Dépenses à se faire rembourser, reliées à l'argent reçu (en ligne seulement) | Fait |
| Partage | Droits par compte (solde, lecture, édition, titulaire) | Fait |
| | Inviter et retirer un membre, plusieurs familles | Fait |
| | Consulter et saisir sans réseau, avec l'application installée | Fait |
| Robustesse | Suppression d'une famille depuis l'application | Fait |
| | Essai d'un mois réel avant de s'y fier | Pas fait |
| Pilotage | Échéances : opérations et virements qui se répètent, calendrier, rappel, rapprochement à l'import ; solde minimal | Fait |
| Budgets | Budgets par catégorie et période, report, partage, objectifs d'épargne | Fait |
| | Provisions pour les factures qui reviennent : mise de côté par mois, payée, annulée, propositions | Fait |
| Accueil | Situation et son évolution, budget avec le prévu, titres réunis, plus détaillé sur ordinateur ([guide](utiliser.md#laccueil)) | Fait |
| | « Ma situation » dans une seule monnaie, au choix ([décision](adr/ADR-034-une-seule-monnaie.md)) | Fait |
| Saisie | Factures QR suisses lues sur l'appareil, en photo, image ou PDF ([guide](utiliser.md#depuis-une-facture-qr), [décision](adr/ADR-018-factures-qr.md)) | Fait |
| | Plusieurs opérations changées d'un coup, catégorie ou projet ([guide](utiliser.md#changer-plusieurs-operations)) | Fait |
| | Noms appris des classements, écarts à trancher ([guide](categories.md#ce-que-talent-apprend), [décision](adr/ADR-035-noms-appris.md)) | Fait |
| | Alias au-dessus des tiers ([guide](categories.md#les-alias), [décision](adr/ADR-030-alias.md)) | Fait |
| Pilotage | Projets hors du budget du mois ([guide](projets.md), [décision](adr/ADR-029-projets.md)) | Fait |
| | Part déjà engagée du budget, durée sans paie, dépenses qui montent | Fait |
| Discrétion | Tous les montants masqués d'un geste ([guide](utiliser.md#masquer-les-montants)) | Fait |
| Rangement | Écrans rangés en six espaces ; sur téléphone, un menu simple et un menu complet ([guide](utiliser.md#se-reperer), [décision](adr/ADR-027-ranger-par-metier.md)) | Fait |
| Langues | Français, anglais, allemand et italien ([décision](adr/ADR-028-quatre-langues.md)) | Fait |
| Titres | Comptes de titres et de crypto : positions, mouvements, cours saisis ou importés, valeur dans les totaux ([guide](titres.md)) | Fait |
| | Ajout d'un titre ou d'une crypto par son symbole ou son ISIN | Fait |
| | Cours automatiques (Yahoo Finance) pour les titres détenus, à confirmer une fois par position | Fait |
| | Imports des courtiers | Fait pour Selma, Revolut Invest et Revolut Crypto |
| | SMI, S&P 500 et Bitcoin sur l'accueil, à la dernière clôture ([guide](titres.md#les-marches)) | Fait |
| Assistant | Serveur MCP en lecture seule avec jeton personnel, éteint par défaut ([guide](assistant.md)) ; pas d’OAuth, donc pas l’application web de Claude | Fait |
| Emprunts | Comptes de prêt : mensualité fixe ou hypothèque, taux datés, tableau des échéances, échéance enregistrée en un geste ([guide](emprunts.md)) | Fait |
| | Pénalités, taux variable suivi seul, prêt donné à quelqu'un | Pas fait |
| Plus tard | Dépenses communes, autres formats | Pas fait |
| | Étiquettes | Pas fait |
| | Cinq dernières opérations d'un tiers | Pas fait |

L'interface, et ce que le serveur écrit, sont en français, anglais, allemand et italien, avec thèmes clair et sombre, couleur au choix de
chaque personne, police au choix (dont
deux pour la lisibilité), menu à gauche ou en haut sur ordinateur, et raccourcis clavier. La cible
d'accessibilité est WCAG 2.2 AA.

## Mesures

| Ce qu'on mesure | Cible |
| --- | --- |
| Écart entre Talent et un relevé validé | Zéro |
| Ligne de relevé comptée deux fois après un réimport | Aucune |
| Donnée privée vue par un autre membre | Aucune |
| Réponse aux écrans courants avec 100 000 opérations | Moins de 500 ms ; un test de volume, lancé à la main, mesure les listes, les rapports, les imports et l'accueil, mais pas encore le reste à vivre, les paiements réguliers, le bilan ni le dossier impôts |
| Perte maximale de données après une panne du serveur | Environ une heure |

## Risques

| Risque | Réponse | Ce qui reste |
| --- | --- | --- |
| Un solde faux passe inaperçu | Montants exacts, aperçu, contrôle avec la banque | Il faut faire le contrôle |
| Fuite entre membres | [Deux contrôles](adr/ADR-003-vie-privee-deux-fois.md) | Un défaut reste possible ; chaque nouvelle route passe par les mêmes tests |
| L'hébergeur lit les données | Annoncé avant l'inscription | Aucune protection technique |
| Serveur perdu | Sauvegarde hors du serveur, restauration vérifiée | Les saisies depuis la dernière sauvegarde |
| Données enfermées | [Export complet](export.md) en JSON et CSV, que l’exploitant peut relire | Recréer une grande famille demande plus de mémoire |
| Un fichier de banque change de format | La ligne illisible est rejetée et montrée | Le lecteur est à corriger |

## Questions ouvertes

- Quel avis faut-il sur la protection des données avant d'accueillir d'autres familles ?
- La saisie sans réseau tient-elle sur iPhone après plusieurs jours sans ouverture ?

Les choix techniques sont dans les [décisions d'architecture](adr/index.md).
