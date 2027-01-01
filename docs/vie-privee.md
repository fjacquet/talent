# Vie privée

Talent tourne sur le serveur de la personne qui l'héberge. Cette page dit ce que ce serveur garde, qui
peut le lire et ce qui en sort.

## Ce que Talent garde

- Votre prénom, ou le nom que vous avez donné. Aucune adresse e-mail, aucun numéro de téléphone,
  aucun mot de passe. La couleur que vous avez choisie pour l’application, et la monnaie de
  « Ma situation ».
- La partie publique de vos clés d'accès, et vos codes de secours sous une forme qui ne permet pas de
  les relire.
- Pour chaque appareil connecté : le navigateur, le système et les dates. Une connexion s'arrête après
  30 jours sans utilisation.
- Ce que vous saisissez ou importez : comptes, IBAN, opérations, tiers, notes, catégories, images, et
  le texte des lignes de banque.
- L'historique des changements. **Une opération supprimée ou modifiée y reste**, avec ses anciennes
  valeurs.

Un relevé importé n'est pas gardé comme fichier : restent son nom, son empreinte et les lignes lues.
Talent ne demande aucun identifiant de banque.

## Qui peut lire

- **Vous et votre famille.** Un nouveau compte n'est visible que de vous. Sur un compte partagé, chacun
  voit ce que [son droit](partager.md#partager-un-compte) permet : avec « Solde seul », le nom et le
  solde ; à partir de « Lecture », tout l'historique.
- **Ce qui est commun à la famille** : les noms des membres, les catégories, les noms connus, les sites
  et logos retenus, et les tiers utilisés sur un compte partagé.
- **Les noms que vous classez, même sur un compte privé** : le nom du tiers, dépense ou recette, et la catégorie entrent dans les
  [noms connus](categories.md#ce-que-talent-apprend). Un magasin, un médecin ou une personne peut donc y être lu par la famille, sans
  montant, date, compte ni auteur. Le site et le logo trouvés pour ce nom sont communs aussi. Supprimez de la liste ce qui ne doit pas y rester ; classer de
  nouveau ce tiers l'y remet.
- **Un administrateur** invite et retire des membres. Ce rôle ne donne accès à aucun compte. **Une exception** : s'il
  essaie de retirer un membre qui est seul titulaire d'un compte ouvert, Talent refuse et le dit. Il apprend donc que ce
  compte existe, même privé, mais ni son nom, ni son solde, ni combien il y en a.
- **Une autre famille** du même serveur ne voit rien de la vôtre. C'est vrai aussi des visiteurs de la démonstration, si
  la personne qui héberge l'a allumée : ils entrent sans clé dans une famille fictive, effacée et refaite chaque nuit.
- **La personne qui héberge le serveur peut techniquement tout lire**, comptes privés compris : la base
  et ses sauvegardes sont entre ses mains. Elle peut aussi créer un lien de secours, et qui ouvre ce
  lien entre à votre place. N'utilisez que le serveur de quelqu'un en qui vous avez confiance. Quand un
  lien de secours est utilisé, la page de la famille le dit à tous ses membres, et l'historique le garde.

Une [facture QR](utiliser.md#depuis-une-facture-qr) est lue sur votre appareil : ni la photo ni le PDF n'arrivent au
serveur, seulement l'opération que vous enregistrez.

## Ce qui sort du serveur

**Pour les logos**, le serveur visite des sites :

- celui que vous saisissez pour un compte ou un tiers ;
- celui de votre banque, si vous laissez le champ **Site de la banque** rempli en créant un compte ;
- quand vous lancez [la recherche des logos](categories.md#sites-et-logos) : les sites connus des
  commerçants, et des adresses devinées à partir de leur nom (`nom.ch`, `nom.com`, `nom.fr`).

Le site visité, et le service de noms (DNS) du serveur, apprennent quel site ce serveur demande, donc
parfois le nom d'un commerçant. La demande va à ce site, et aux adresses vers lesquelles il
renvoie pour son icône : aucun montant, aucun compte, aucun
identifiant.

**Pour les catégories proposées**, et seulement si la personne qui héberge a réglé un service d'IA,
quand vous appuyez sur **Proposer des catégories** dans l'aperçu d'un import. Partent vers ce service,
dans une seule demande :

- le **nom des commerçants payés par carte** (100 au plus) ;
- les **noms des catégories de départ** de dépenses qui portent encore ce nom, sauf celles qui désignent
  des personnes (famille, enfants, cadeaux…). Les noms de catégories que la famille a écrits ne partent
  jamais.

Talent ne devine pas qu'une ligne est un achat : il faut que **le fichier le dise** (paiement par carte
d'un relevé bancaire camt, relevé Viseca avec le nom du commerçant, « CARD_PAYMENT » de Revolut). Ne
partent donc jamais : un virement, un ordre permanent, TWINT, un salaire, un prélèvement, un CSV dont
vous avez choisi les colonnes, ni une ligne dont le genre n'est pas connu. D'une ligne de carte, seul le
nom du commerçant part, sans les mots qui contiennent un chiffre ni ce qui suit une virgule : jamais un
montant, une date, un compte, une note ni le texte entier de la banque. La ville part si le relevé la
colle au nom.

De plus, un nom d'au moins deux mots sans mot de métier (boulangerie, restaurant, garage…) est pris pour
celui d'une personne et laissé de côté, sauf s'il est exactement celui d'une marque connue de Talent
(« Coop Pronto », « Burger King »), tout comme un nom qui contient une civilité ou le prénom d'un
membre de la famille. **Un commerce qui porte le nom de son propriétaire peut partir : c'est le nom du
commerce** (« Garage Dupont », ou le nom seul en un mot). Le service apprend ces noms et l'adresse de
votre serveur ; ses conditions disent ce qu'il en garde.

**Pour les cours des titres et de la crypto**, le serveur interroge **Yahoo Finance**. C'est allumé
par défaut.

Pour [les marchés](titres.md#les-marches) de l'accueil, il demande le SMI, le S&P 500 et le Bitcoin **pour
toutes les familles, avec ou sans titres** : au plus une fois par jour et par indice, et une fois de plus
après un redémarrage. Seuls partent le symbole de l'indice (trois symboles fixes) et une date.

Pour un titre détenu sans cotation, **son ISIN, ou son symbole s'il n'a pas d'ISIN, part sans qu'on appuie sur un
bouton**, pour [choisir sa cotation](titres.md#les-cours-automatiques) : quand une personne qui a le droit
« Édition » sur le compte ouvre l'accueil ou les positions, au plus une fois par jour et par position (et de nouveau
après un redémarrage), avec la date d'un prix connu. **Pas de cours pour ce titre** l'arrête. Pour un titre
en francs sans réponse en francs, le serveur demande aussi le même code à la bourse suisse (suivi de `.SW`),
de lui-même comme dans « Choisir la cotation ».

Pour une crypto sans ISIN, rien ne part avant qu'une personne cherche une cotation : en ajoutant un
titre à un compte, ou sur la page d'un titre. Partent alors le texte cherché (un symbole ou un ISIN, celui du titre
sur sa page) et, à l'ajout, **la date donnée avec le symbole** de la cotation choisie, pour son cours de
ce jour-là. Ensuite, à l'ouverture de Talent et au plus une fois par jour pour chaque position détenue :
son symbole confirmé, avec la date depuis laquelle les cours manquent (la première fois, celle du premier
mouvement ; toujours un jour plus tôt). Jamais une quantité,
un montant, un compte, un nom de personne ni de famille. Yahoo voit l'adresse du serveur et peut donc
savoir quels titres y sont suivis. Le service n'est pas officiel, et Yahoo n'a aucun lien avec Talent.

Quand Yahoo ne connaît pas un ISIN, le serveur le cherche chez **OpenFIGI**, un annuaire public des titres,
pour en trouver le symbole : de lui-même pour un titre détenu sans cotation, ou quand vous cherchez cet
ISIN. Seul l'ISIN part, sans date ni rien d'autre. OpenFIGI voit l'adresse du serveur.

**Pour « Ma situation » dans une seule monnaie**, le serveur télécharge le fichier public des cours de la **Banque centrale
européenne**, entier et le même pour tous, quelques fois par jour et seulement si quelqu'un a fait ce choix. Ni vos monnaies,
ni une date, ni un montant ne partent ; la banque voit l'adresse du serveur.

La personne qui héberge éteint tout cela avec le réglage `TALENT_QUOTES=off`.

**Un assistant IA**, si la personne qui héberge l'a permis (`TALENT_MCP=on`) et si vous créez un jeton :
ses questions reçoivent ce que vous voyez, **montants, libellés et notes compris**, et l'envoient au
service d'IA que vous utilisez. Le serveur n'envoie rien de lui-même. Voir [Assistant IA](assistant.md).

**Les sauvegardes** partent chiffrées vers un autre espace de stockage, choisi par la personne qui
héberge.

Hors ce fichier de la Banque centrale européenne, Talent ne va chercher aucun taux de change. Il n'envoie rien à l'auteur du projet : ni statistiques, ni
rapports d'erreur, ni données des autres installations. L'interface ne charge rien d'un autre site. Le
guide que vous lisez est publié sur GitHub Pages : l'ouvrir, c'est visiter un site de GitHub.

## Sur votre appareil

- **Application installée** : une copie de vos comptes, non chiffrée, et les ajouts pas encore envoyés.
  La copie est effacée à la déconnexion ; les ajouts restent si vous choisissez de les garder. Voir
  [Sans réseau](hors-ligne.md#ce-que-garde-lappareil).
- **Onglet du navigateur** : pas de copie de vos comptes.
- **Dans les deux cas** : un témoin de connexion (cookie), quelques préférences (langue, thème, style, couleur, police,
  place du menu, menu simple ou complet, espaces dépliés, raccourcis, famille affichée, dernier compte utilisé) et, dans le cache du navigateur, les images des
  logos déjà affichés, qui peuvent y rester après la déconnexion.

## Journaux

Pour chaque requête, Talent note la méthode, le chemin, le code de réponse et la durée : ni montant, ni
libellé, ni jeton, ni adresse IP. En cas de panne, il note aussi le message d'erreur. L'adresse IP sert,
en mémoire seulement, à limiter les essais. Un serveur placé devant Talent tient ses propres journaux :
mal réglé, il peut garder les noms et les mots cherchés.

## Sauvegardes : combien de temps

Avec les réglages fournis, une sauvegarde a lieu toutes les heures. Sont gardées : toutes celles des 7
derniers jours, puis une par jour sur 14 jours, une par semaine sur 8 semaines et une par mois sur 12
mois. La personne qui héberge peut changer ces réglages, et les copies qu'elle fait à la main (avant une
mise à jour, pendant une restauration) restent jusqu'à ce qu'elle les supprime.

## Exporter et effacer

- [Dossier impôts](impots.md) : les chiffres d'une année de ce que vous lisez, avec la fin du numéro de
  vos comptes. Le CSV est en clair : gardez-le en lieu sûr.
- [Exporter](export.md) : tout ce que vous voyez, en JSON et CSV, après une nouvelle vérification de
  votre clé d'accès. Le fichier est en clair : gardez-le en lieu sûr.
- Effacer une famille : un administrateur le demande dans l'application, après une nouvelle
  vérification de sa clé et en tapant le nom de la famille. Elle devient aussitôt inaccessible à tous
  sur le serveur ; une application installée restée sans réseau montre encore sa copie jusqu'au
  prochain contact, 30 jours au plus. Pendant 30 jours, la personne qui héberge peut reprendre la
  famille ; ensuite, elle est effacée du serveur dans la journée, avec les personnes qui n'ont pas
  d'autre famille et aucun moyen de se connecter (ni clé d'accès ni code de secours). Avec les réglages
  fournis, les sauvegardes la perdent au plus douze mois après cet effacement.
- Effacer votre compte : quand vous n'avez plus de famille (une famille supprimée compte encore pendant
  ses 30 jours), « Supprimer mon compte » retire vos clés, vos connexions, vos codes, et ce que
  l'appareil gardait pour vous. Votre nom est effacé, sauf s'il figure dans l'historique d'une autre
  famille dont vous avez été membre : il y reste tant qu'elle existe.
