# Talent

Budget familial en plusieurs devises, à installer sur son propre serveur et à utiliser depuis un
navigateur, sur téléphone comme sur ordinateur.

*This documentation is in French. The application itself is in French and English.*

!!! warning "Version 0.2"
    C'est une première version : des écrans peuvent encore changer. Gardez vos relevés de banque et
    vérifiez vos sauvegardes.

## Ce que l'on peut faire aujourd'hui

- [S'inscrire](commencer.md) avec une invitation et se connecter avec une clé d'accès, sans mot de passe.
- [Voir où l'on en est](utiliser.md#laccueil) : sa situation, son budget et ses titres, dès l'ouverture.
- [Faire ses comptes sur un ordinateur](utiliser.md) : ce qui reste à faire dans l'ordre, budget en tableau, contrôle côte à côte.
- [Tenir ses comptes](utiliser.md) en plusieurs devises : dépenses, revenus, virements et changes.
- [Importer ses relevés](importer.md) de banque, avec un aperçu avant toute écriture.
- [Contrôler un mois](controler.md) avec la banque, puis le verrouiller.
- [Lire ses rapports](rapports.md) : dépenses et revenus par catégorie, tiers ou compte, d'où vient l'argent et
  où il va (Sankey), courbe du patrimoine net et prévision des soldes.
- [Suivre ses échéances](echeances.md) : loyer, salaire, virements qui se répètent, et un solde minimal par compte.
- [Tenir un budget](budgets.md) et des objectifs d'épargne.
- [Suivre ses titres et sa crypto](titres.md) : positions, coût, valeur et cours automatiques.
- [Exporter toutes ses données](export.md) en JSON et CSV.
- [Classer ses dépenses](categories.md) et importer les noms déjà connus de
  [camt-csv](https://fjacquet.github.io/camt-csv/).
- [Sans réseau](hors-ligne.md) : lire ses comptes et saisir une dépense sans connexion, avec
  l'application installée.
- [Partager](partager.md) : inviter une personne dans sa famille et choisir, compte par compte, ce
  qu'elle voit.

Des réponses courtes sont dans les [questions fréquentes](faq.md). Le projet est décrit dans le
[document produit](PRD.md) et les [décisions d'architecture](adr/index.md).

## Trois principes

- **Pas de faux chiffres.** 48 EUR restent 48 EUR. Il y a un total par devise, jamais de conversion cachée.
- **Privé par défaut.** Un nouveau compte n'est visible que de vous.
- **Rien ne part ailleurs sans raison.** L'interface ne charge rien d'un autre site. Le serveur visite un
  site seulement pour y chercher un logo : celui que vous saisissez, celui de votre banque proposé à la
  création d'un compte, ou ceux des commerçants quand vous demandez leurs logos.

La personne qui héberge le serveur peut techniquement lire toute la base, comptes privés compris.
