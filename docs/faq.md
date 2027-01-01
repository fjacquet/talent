# Questions fréquentes

## J'ai perdu mon téléphone

Sur un autre appareil, connectez-vous avec votre clé d'accès si elle y est synchronisée. Sinon choisissez
**Utiliser un code de secours**, puis créez une nouvelle clé : vous avez dix minutes.

Ensuite, dans **Réglages**, retirez la clé du téléphone perdu et **déconnectez** l'appareil. Retirer une clé
met aussi fin aux connexions qu'elle a ouvertes. S'il vous reste peu de codes, créez-en de nouveaux.

Sans clé ni code, demandez un lien à la personne qui héberge le serveur. L'ouvrir retire vos anciennes
clés, vos appareils connectés et vos anciens codes. La page de chacune de vos familles dit ensuite à ses
membres que votre accès a été rétabli par un lien de l'opérateur, et quand.

## J'ai importé le mauvais fichier

Tant que vous êtes sur l'aperçu, rien n'est écrit : **Abandonner** suffit.

Après l'import, ouvrez **Importer** (espace **Banque**), puis **Retirer** dans la liste des imports déjà faits. Il
s'annule en entier : on ne peut pas retirer une seule ligne. Talent refuse si une opération de cet import
a été modifiée, si elle fait partie d'un relevé validé ou si son compte est clôturé. Déverrouillez le
relevé ou rouvrez le compte ; après une modification, corrigez à la main.

## Pourquoi y a-t-il un écart avec la banque ?

- une opération saisie qui n'est pas sur le relevé, ou saisie deux fois ;
- une opération oubliée, ou une ligne que vous n'avez pas importée ;
- un solde de départ ou une date de départ à corriger ;
- une période dont le relevé manque ;
- une opération encore **prévue** ou **annulée**, qui ne compte pas dans le solde.

Le [contrôle avec la banque](controler.md) aide à trouver. L'ajustement vient en dernier.

## Que voient les autres ?

Un compte reste privé tant que vous ne le partagez pas, et vous choisissez ce que chacun peut faire :
[Partager](partager.md). Les catégories et les [noms connus](categories.md) sont communs à toute la
famille. Une autre famille du même serveur ne voit rien de la vôtre.

## Que voit la personne qui héberge ?

Techniquement, tout : comptes privés, montants, tiers, notes et texte des lignes de banque. Les fichiers
importés eux-mêmes ne sont pas gardés. Les journaux de Talent ne contiennent ni montant ni libellé ; ceux
d'un serveur placé devant lui peuvent garder les noms et les mots cherchés, s'il est mal réglé. Utilisez
seulement le serveur de quelqu'un en qui vous avez confiance.

## Comment ajouter mes titres ou ma crypto ?

Créez un compte **Titres et crypto**, puis **Nouveau titre** : tapez un symbole (`BTC`, `NESN.SW`) ou un ISIN,
choisissez la cotation, puis donnez la quantité, la date et le coût. **Saisir à la main** reste possible.
Selma, Revolut Invest et Revolut Crypto s'importent. Voir [Titres et crypto](titres.md#commencer).

## « Modifié entre-temps », que faire ?

Une autre personne, ou vous sur un autre appareil, a changé la même chose pendant que vous écriviez. Votre
version n'a pas été enregistrée, et la sienne est intacte. Rouvrez pour voir les nouvelles valeurs, puis
refaites votre changement s'il est encore utile.

## Est-ce que mes données partent ailleurs ?

L'interface ne charge rien d'un autre site. Le serveur, lui, peut contacter :

- **Yahoo Finance**, pour les cours de vos titres et de votre crypto : le texte cherché, un symbole ou un ISIN, et
  une date. L'ISIN d'un titre détenu sans cotation, ou son symbole s'il n'a pas d'ISIN, part de lui-même, pour la choisir, avec au besoin le code de la même cotation en Suisse. Jamais une quantité, un montant ni un nom. Au plus une fois par jour, il lui demande aussi le SMI,
  le S&P 500 et le Bitcoin, pour toutes les familles, avec ou sans titres : seuls partent un symbole et une
  date. La personne qui héberge peut tout éteindre (`TALENT_QUOTES=off`) ;
- **OpenFIGI**, un annuaire public des titres : seulement un ISIN que Yahoo Finance ne connaît pas, pour en trouver le
  symbole. Le même réglage l'éteint ;
- la **Banque centrale européenne**, si quelqu'un choisit de voir sa situation dans une seule monnaie : il télécharge son fichier
  public des cours, sans rien dire de vos comptes. Le même réglage l'éteint ;
- **un service d'IA**, seulement si la personne qui héberge en a réglé un : des noms de commerçants, sur demande ;
- **des sites, pour un logo**.

Un [assistant IA](assistant.md) à qui vous donnez un jeton reçoit ce que vous voyez, montants compris, si la personne qui
héberge l'a permis.

Les détails sont dans [Vie privée](vie-privee.md). Pour un logo, le serveur visite celui que
vous saisissez, celui de votre banque quand vous créez un compte et laissez le champ **Site de la
banque** rempli, et ceux des commerçants quand vous lancez [la recherche des logos](categories.md#sites-et-logos). Voir [ADR-014](adr/ADR-014-logos.md).

## Où est passé un écran ?

Les écrans sont rangés en [six espaces](utiliser.md#se-reperer). Sur un téléphone, le menu simple ne propose
que l'essentiel : touchez **Avancé**, puis **Espaces**.

## Comment changer de langue ?

**Réglages**, **Cet appareil**, **Langue** : français, anglais, allemand ou italien. Voir
[Langue](utiliser.md#langue).

## Puis-je saisir sans réseau ?

Oui, avec l'application installée sur l'écran d'accueil (pas dans un onglet du navigateur), pour une
dépense ou un revenu : l'ajout est gardé sur l'appareil et part à la prochaine ouverture avec du réseau. Les virements, les modifications, les imports et le partage demandent le réseau.
Voir [Sans réseau](hors-ligne.md).

## Que veut dire « Dernière sauvegarde » ?

Les réglages disent aux administrateurs de la famille, sous **Famille**, quand le serveur a envoyé sa
dernière copie de sauvegarde ailleurs. Après plus de 3 heures, un avertissement s'affiche aussi sur leur
accueil : prévenez la personne qui héberge. Les autres membres ne voient rien. Pour un administrateur, si
la ligne n'apparaît pas du tout, soit le serveur n'a jamais noté de sauvegarde, soit il est sans réseau.

## Comment quitter Talent ?

- [Exportez toutes vos données](export.md) depuis les réglages, en JSON et en CSV.
  Gardez vos relevés de banque.
- Vous pouvez [quitter une famille](partager.md#quitter-ou-retirer) où il reste quelqu'un d'autre.
- Un administrateur peut [supprimer la famille](partager.md#supprimer-la-famille) ; qui n'a plus de
  famille peut ensuite [supprimer son compte](partager.md#supprimer-son-compte).
- Les sauvegardes déjà faites peuvent garder vos données jusqu'à douze mois après leur effacement du
  serveur, avec les réglages fournis.
- Supprimez ensuite l'icône de l'application, et la clé d'accès dans votre gestionnaire de mots de passe.
